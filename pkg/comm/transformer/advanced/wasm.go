// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"os"
	"path/filepath"
	"sync"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/httpclient"

	"github.com/gsoultan/hermod/pkg/comm/transformer"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

func init() {
	transformer.Register("wasm", &WasmTransformer{
		cache: make(map[string]wazero.CompiledModule),
	})
}

type WasmTransformer struct {
	mu      sync.RWMutex
	runtime wazero.Runtime
	cache   map[string]wazero.CompiledModule
}

func (t *WasmTransformer) getRuntime(ctx context.Context) wazero.Runtime {
	t.mu.RLock()
	if t.runtime != nil {
		defer t.mu.RUnlock()
		return t.runtime
	}
	t.mu.RUnlock()

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.runtime == nil {
		// Close a module when its call's context ends, so a module that
		// never returns is stopped at the run limit or when the workflow
		// stops, instead of holding the workflow forever.
		t.runtime = wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithCloseOnContextDone(true))
		wasi_snapshot_preview1.MustInstantiate(ctx, t.runtime)
	}
	return t.runtime
}

// Both module downloads go through pkg/infra/httpclient rather than http.Get.
//
// http.Get has no timeout — http.DefaultClient's is zero — so a server that
// accepted the connection and then stalled held this call forever, and with it
// whichever worker was preparing the transformer. It also performs no SSRF
// check, and the URL here comes from configuration: pointing it at
// 169.254.169.254 or an internal address made the server fetch on the caller's
// behalf.
//
// Both matter more here than almost anywhere else in this codebase, because
// what arrives is not data. It is a WebAssembly module that is about to be
// compiled and executed.
//
// The SSRF guard blocking private ranges is the right trade for *this* fetch
// specifically. It would be the wrong trade for a data source: Hermod is
// self-hosted, and reading from an internal HTTP service is an ordinary thing
// to configure, not an attack. Those call sites need timeouts, not this
// client.
func (t *WasmTransformer) Prepare(config map[string]any) (map[string]any, error) {
	var bin []byte
	var err error

	pluginID, _ := config["pluginID"].(string)
	if pluginID != "" {
		cachePath := filepath.Join("data", "plugins", pluginID+".wasm")
		bin, err = os.ReadFile(cachePath)
		if err != nil {
			return config, fmt.Errorf("failed to read plugin %s: %w", pluginID, err)
		}
	} else {
		wasmURL, _ := config["wasmURL"].(string)
		marketplaceID, _ := config["marketplaceID"].(string)
		// The io.ReadAll error has to be checked. `resp, err := http.Get(...)`
		// declares an err scoped to this branch, so `bin, err = io.ReadAll(...)`
		// wrote to a variable nothing looked at again: a download truncated
		// mid-transfer produced a partial module that was then compiled and run.
		// A truncated WASM binary is not a safe thing to execute.
		if marketplaceID != "" {
			url := fmt.Sprintf("https://marketplace.hermod.io/api/v1/plugins/%s/download", marketplaceID)
			resp, err := httpclient.Fetch(context.Background(), url)
			if err != nil {
				return config, fmt.Errorf("failed to fetch from marketplace: %w", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return config, fmt.Errorf("marketplace returned HTTP %d for plugin %s", resp.StatusCode, marketplaceID)
			}
			bin, err = io.ReadAll(resp.Body)
			if err != nil {
				return config, fmt.Errorf("failed to read plugin %s from marketplace: %w", marketplaceID, err)
			}
		} else if wasmURL != "" {
			resp, err := httpclient.Fetch(context.Background(), wasmURL)
			if err != nil {
				return config, fmt.Errorf("failed to fetch from url: %w", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return config, fmt.Errorf("wasm url returned HTTP %d", resp.StatusCode)
			}
			bin, err = io.ReadAll(resp.Body)
			if err != nil {
				return config, fmt.Errorf("failed to read wasm from url: %w", err)
			}
		} else if b, ok := config["wasmBytes"].([]byte); ok {
			bin = b
		} else if s, ok := config["wasmBytes"].(string); ok {
			bin = []byte(s)
		}
	}

	if len(bin) > 0 {
		config["_parsed_bin"] = bin
		// Pre-compile
		r := t.getRuntime(context.Background())
		compiled, err := r.CompileModule(context.Background(), bin)
		if err == nil {
			config["_parsed_compiled"] = compiled
		}
	}

	return config, nil
}

func (t *WasmTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}

	functionName, _ := config["function"].(string)
	if functionName == "" {
		functionName = "transform"
	}

	var compiled wazero.CompiledModule
	if c, ok := config["_parsed_compiled"].(wazero.CompiledModule); ok {
		compiled = c
	} else {
		// Fallback for one-off tests or if Prepare failed
		var bin []byte
		if b, ok := config["_parsed_bin"].([]byte); ok {
			bin = b
		} else {
			// (Reloading logic removed for brevity in Transform - Prepare should handle it)
			return msg, errors.New("wasm binary not found or not prepared")
		}

		r := t.getRuntime(ctx)
		var err error
		compiled, err = r.CompileModule(ctx, bin)
		if err != nil {
			return msg, fmt.Errorf("failed to compile wasm module: %w", err)
		}
	}

	// Prepare data for WASM
	inputData, err := json.Marshal(msg.Data())
	if err != nil {
		return msg, err
	}

	stdout := &wasmBuffer{}
	// WithName(""): every record gets its own anonymous instance. A module
	// built with a name section (Rust and TinyGo builds have one) otherwise
	// takes that name, and wazero refuses a second instance of a name while
	// the first runs, so concurrent records failed with "has already been
	// instantiated".
	modCfg := wazero.NewModuleConfig().
		WithName("").
		WithStdin(io.NopCloser(wasmReader(inputData))).
		WithStdout(stdout).
		WithStderr(io.Discard)

	runCtx, cancel := scriptContext(ctx)
	defer cancel()
	r := t.getRuntime(ctx)
	mod, err := r.InstantiateModule(runCtx, compiled, modCfg)
	if err != nil {
		if stopped := scriptStopped(runCtx, "wasm module"); stopped != nil {
			return msg, stopped
		}
		return msg, fmt.Errorf("failed to instantiate wasm module: %w", err)
	}
	defer func() { _ = mod.Close(context.WithoutCancel(ctx)) }()

	f := mod.ExportedFunction(functionName)
	if f == nil {
		return msg, fmt.Errorf("wasm function %s not found", functionName)
	}

	_, err = f.Call(runCtx)
	if err != nil {
		if stopped := scriptStopped(runCtx, "wasm module"); stopped != nil {
			return msg, stopped
		}
		return msg, fmt.Errorf("wasm execution failed: %w", err)
	}

	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return msg, fmt.Errorf("failed to parse wasm output: %w", err)
	}

	for k, v := range result {
		msg.SetData(k, v)
	}

	return msg, nil
}

type wasmBuffer struct {
	buf []byte
	mu  sync.Mutex
}

func (b *wasmBuffer) Write(p []byte) (n int, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *wasmBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf
}

func wasmReader(data []byte) io.Reader {
	return &readerWrapper{data: data}
}

type readerWrapper struct {
	data []byte
	off  int
}

func (r *readerWrapper) Read(p []byte) (n int, err error) {
	if r.off >= len(r.data) {
		return 0, io.EOF
	}
	n = copy(p, r.data[r.off:])
	r.off += n
	return n, nil
}
