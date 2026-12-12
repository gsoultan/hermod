// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Uploads. The image field drew a file input, and the handler read only the
// text parts of the post, so every uploaded file was dropped without a word
// and the submission arrived as if nothing had been attached.
// ---------------------------------------------------------------------------

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

type part struct{ field, name, body string }

func multipartPost(t *testing.T, h *FormHandler, parts []part) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Ada")
	for _, p := range parts {
		fw, err := mw.CreateFormFile(p.field, p.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(p.body))
	}
	_ = mw.Close()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", &buf)
	r.SetPathValue("path", "contact")
	r.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	return rec
}

func uploadForm(field string) (*FormHandler, *recordingStore) {
	return handlerFor(map[string]string{"path": "contact", "bot_protection": "false",
		"fields": `[{"name":"name","label":"Name","type":"text"},` + field + `]`})
}

func TestAnUploadedImageArrivesWithTheSubmission(t *testing.T) {
	h, store := uploadForm(`{"name":"photo","label":"Photo","type":"image","required":true}`)
	rec := multipartPost(t, h, []part{{"photo", "../../etc/me.png", string(pngBytes)}})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	var data map[string]json.RawMessage
	_ = json.Unmarshal(store.got[0].Data, &data)
	var files []struct {
		Name, Type, SHA256, Data string
		Size                     int
	}
	if err := json.Unmarshal(data["photo"], &files); err != nil || len(files) != 1 {
		t.Fatalf("photo arrived as %s", data["photo"])
	}
	f := files[0]
	sum := sha256.Sum256(pngBytes)
	if f.Type != "image/png" || f.Size != len(pngBytes) || f.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("file details wrong: %+v", f)
	}
	if f.Name != "me.png" {
		t.Errorf("the file name kept its path: %q", f.Name)
	}
	if got, _ := base64.StdEncoding.DecodeString(f.Data); !bytes.Equal(got, pngBytes) {
		t.Error("the file's contents did not arrive intact")
	}
}

func TestARequiredUploadIsRequired(t *testing.T) {
	h, store := uploadForm(`{"name":"photo","label":"Photo","type":"image","required":true}`)
	if rec := multipartPost(t, h, nil); rec.Code != http.StatusBadRequest || len(store.got) != 0 {
		t.Errorf("a missing required upload answered %d", rec.Code)
	}
}

// TestAnUploadIsJudgedByItsContentsNotItsName: a script renamed .png is still
// a script, and SVG and HTML carry script of their own.
func TestAnUploadIsJudgedByItsContentsNotItsName(t *testing.T) {
	for name, body := range map[string]string{
		"html named png": "<html><script>alert(1)</script></html>",
		"svg":            `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`,
		"exe":            "MZ\x90\x00\x03\x00\x00\x00",
	} {
		h, store := uploadForm(`{"name":"photo","label":"Photo","type":"image"}`)
		if rec := multipartPost(t, h, []part{{"photo", "cat.png", body}}); rec.Code != http.StatusBadRequest || len(store.got) != 0 {
			t.Errorf("%s: answered %d", name, rec.Code)
		}
	}
	h, store := uploadForm(`{"name":"doc","label":"Document","type":"file","accept":["application/pdf"]}`)
	if rec := multipartPost(t, h, []part{{"doc", "a.pdf", string(pngBytes)}}); rec.Code != http.StatusBadRequest || len(store.got) != 0 {
		t.Errorf("a PNG sent as the only-PDF field answered %d", rec.Code)
	}
}

func TestUploadsKeepToTheirSizeAndCount(t *testing.T) {
	h, store := uploadForm(`{"name":"photo","label":"Photo","type":"image","max_size_mb":1}`)
	big := string(pngBytes) + strings.Repeat("x", 1<<20)
	if rec := multipartPost(t, h, []part{{"photo", "a.png", big}}); rec.Code != http.StatusBadRequest || len(store.got) != 0 {
		t.Errorf("a file over the field's 1 MB answered %d", rec.Code)
	}
	h, store = uploadForm(`{"name":"photo","label":"Photo","type":"image","max_files":2}`)
	three := []part{{"photo", "a.png", string(pngBytes)}, {"photo", "b.png", string(pngBytes)}, {"photo", "c.png", string(pngBytes)}}
	if rec := multipartPost(t, h, three); rec.Code != http.StatusBadRequest || len(store.got) != 0 {
		t.Errorf("three files against a limit of two answered %d", rec.Code)
	}
}

// TestAFileTheFormDoesNotAskForIsDropped: a part under a name no upload field
// has is not stored.
func TestAFileTheFormDoesNotAskForIsDropped(t *testing.T) {
	h, store := uploadForm(`{"name":"photo","label":"Photo","type":"image"}`)
	if rec := multipartPost(t, h, []part{{"other", "x.png", string(pngBytes)}}); rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(string(store.got[0].Data), "other") {
		t.Errorf("an unasked-for file was stored: %s", store.got[0].Data)
	}
}

// TestUploadFieldsAreDrawnWithWhatTheyAccept: the page tells the browser which
// types and how many files, so the file picker offers only those.
func TestUploadFieldsAreDrawnWithWhatTheyAccept(t *testing.T) {
	h := &FormHandler{}
	got := h.RenderField(FormField{Name: "doc", Label: "Document", Type: "file", Accept: []string{"application/pdf"}, MaxFiles: 3})
	for _, want := range []string{`type="file"`, `accept="application/pdf"`, ` multiple`} {
		if !strings.Contains(got, want) {
			t.Errorf("file field drawn without %s:\n%s", want, got)
		}
	}
	img := h.RenderField(FormField{Name: "photo", Label: "Photo", Type: "image"})
	if !strings.Contains(img, `accept="image/png,image/jpeg,image/gif,image/webp"`) {
		t.Errorf("image field does not list the image types it takes:\n%s", img)
	}
}
