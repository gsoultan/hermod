// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// site is a small web application. It is allowed as 127.0.0.1; the same
// server reached as localhost stands for a website that is not.
type site struct {
	srv  *httptest.Server
	mu   sync.Mutex
	hits []string
	form url.Values
}

const shop = `<!doctype html><title>Shop</title>
<h1>Orders</h1>
<form id=f action=/save method=post>
  <label>Customer <input name=customer value="old name"></label>
  <label>Token <input name=token></label>
  <label>Due <input name=due type=date></label>
  <label>Country <select name=country><option value="">-</option><option value=ID>Indonesia</option><option value=SG>Singapore</option></select></label>
  <label><input name=vip type=checkbox> VIP</label>
  <button>Save order</button>
</form>
<button id=late style="display:none" onclick="document.getElementById('out').textContent='late clicked'">Late</button>
<button id=off disabled>Off</button>
<button id=under>Under</button><div id=cover style="display:none;position:fixed;inset:0;background:#fff8"></div>
<p id=out>nothing yet</p>
<a id=next target=_blank href="/next?session=s3cret">Next page</a>
<a id=away href="//OTHER/next">Leave</a>
<a id=bounce href="/bounce">Bounce</a>
<table id=t><thead><tr><th>No</th><th>Total</th><th></th></tr></thead><tbody><tr><td>A-1</td><td>10.00</td><td>x</td></tr><tr><td>A-2</td><td>20.50</td><td>y</td></tr></tbody></table>
<button id=ask onclick="document.getElementById('out').textContent=confirm('Delete it?')">Delete</button>
<button id=xhr onclick="fetch('/api',{method:'POST',body:'x'}).then(()=>out.textContent='sent',()=>out.textContent='refused')">Send by script</button>
<script>setTimeout(()=>{document.getElementById('late').style.display=''},400)</script>`

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	other := strings.Replace(r.Host, "127.0.0.1", "localhost", 1)
	s.mu.Lock()
	s.hits = append(s.hits, r.Method+" "+r.Host+r.URL.Path)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	switch r.URL.Path {
	case "/":
		fmt.Fprint(w, strings.ReplaceAll(shop, "OTHER", other))
	case "/save":
		_ = r.ParseForm()
		s.mu.Lock()
		s.form = r.PostForm
		s.mu.Unlock()
		fmt.Fprint(w, `<title>Saved</title><p id=no>Order SO-77 saved</p>`)
	case "/next":
		fmt.Fprint(w, `<title>Next</title><p>The next page</p>`)
	case "/bounce":
		http.Redirect(w, r, "http://"+other+"/next", http.StatusFound)
	case "/worker.js":
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprintf(w, `fetch("http://%[1]s/from-worker",{mode:"no-cors"}).catch(()=>{}).then(()=>{try{new WebSocket("ws://%[1]s/ws-worker")}catch(e){};setTimeout(()=>postMessage("done"),300)})`, other)
	case "/sneaky":
		fmt.Fprintf(w, `<title>Sneaky</title><p id=out></p>
<iframe src="http://%[1]s/frame"></iframe><img src="http://%[1]s/img">
<script>
fetch("http://%[1]s/fetch",{mode:"no-cors"}).catch(()=>{});
navigator.sendBeacon("http://%[1]s/beacon","x");
try{new WebSocket("ws://%[1]s/ws")}catch(e){}
try{document.createElement("iframe").contentWindow}catch(e){}
const f=document.createElement("iframe");document.body.append(f);try{new f.contentWindow.WebSocket("ws://%[1]s/ws-frame")}catch(e){}
const a=document.createElement("a");a.target="_blank";a.href="http://%[1]s/popup";a.rel="noopener";document.body.append(a);
new Worker("/worker.js").onmessage=()=>{out.textContent="done"};
</script><form id=pf target=_blank action="http://%[1]s/popform"></form><script>pf.submit()</script>`, other)
	case "/ws", "/ws-frame", "/ws-worker", "/live":
		up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		if c, err := up.Upgrade(w, r, nil); err == nil {
			_ = c.WriteMessage(websocket.TextMessage, []byte("hello"))
			_ = c.Close()
		}
	case "/socket":
		fmt.Fprint(w, `<title>Socket</title><p id=out></p><script>try{new WebSocket("ws://"+location.host+"/live").onmessage=(e)=>{out.textContent=e.data}}catch(e){out.textContent="no socket"}</script>`)
	default:
		fmt.Fprint(w, "ok")
	}
}

func (s *site) saw(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.hits, func(h string) bool { return strings.Contains(h, part) })
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{}
	s.srv = httptest.NewServer(s)
	t.Cleanup(s.srv.Close)
	return s
}

// testLauncher is the worker's own browser, or a skip where there is none.
func testLauncher(t *testing.T) *Launcher {
	t.Helper()
	if testing.Short() {
		t.Skip("starts a real browser")
	}
	l := NewLauncher(os.Getenv)
	if err := l.Available(); err != nil {
		// Set where a browser is expected, so that its absence is not a pass.
		if os.Getenv("HERMOD_TEST_BROWSER") == "required" {
			t.Fatalf("no browser: %v", err)
		}
		t.Skipf("no browser: %v", err)
	}
	return l
}

func open(t *testing.T, l *Launcher, opts Options) *Session {
	t.Helper()
	if opts.Hosts == nil {
		opts.Hosts, _ = ParseHosts([]string{"127.0.0.1"})
	}
	s, err := l.Open(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

const soon = 3 * time.Second

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func css(sel string) Target { return Target{Selector: sel} }

func TestSession_FillsInAFormAndReadsTheAnswer(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	ctx := t.Context()
	must(t, s.Goto(ctx, web.srv.URL))

	if got := s.Name(ctx, css("[name=vip]")) + s.Name(ctx, css("#nowhere")); got != "VIP" {
		t.Errorf("the page calls it %q", got)
	}
	must(t, s.Fill(ctx, css("[name=customer]"), `Ada "Q" Lovelace`, false, soon))
	must(t, s.Fill(ctx, css("[name=token]"), "tok-1", true, soon))
	must(t, s.Fill(ctx, css("[name=due]"), "2026-03-04", false, soon))
	must(t, s.Select(ctx, css("[name=country]"), "singapore", soon))
	must(t, s.Click(ctx, css("[name=vip]"), soon))
	must(t, s.Click(ctx, Target{Selector: "button", Text: "save ORDER"}, soon))

	got, err := s.Read(ctx, css("#no"), "", soon)
	must(t, err)
	if got != "Order SO-77 saved" {
		t.Errorf("read %q", got)
	}
	web.mu.Lock()
	defer web.mu.Unlock()
	want := url.Values{"customer": {`Ada "Q" Lovelace`}, "token": {"tok-1"}, "due": {"2026-03-04"}, "country": {"SG"}, "vip": {"on"}}
	if web.form.Encode() != want.Encode() {
		t.Errorf("the site received %v, want %v", web.form, want)
	}
}

func TestSession_WaitsForWhatIsNotReadyAndSaysWhatIsMissing(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	ctx := t.Context()
	must(t, s.Goto(ctx, web.srv.URL))
	must(t, s.Click(ctx, css("#late"), soon))
	must(t, s.Wait(ctx, Target{Text: "Late clicked"}, soon))

	short := 200 * time.Millisecond
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"missing":   {s.Click(ctx, css("#nope"), short), "#nope is not on the page"},
		"text":      {s.Click(ctx, Target{Selector: "button", Text: "Nope"}, short), `showing "Nope"`},
		"disabled":  {s.Click(ctx, css("#off"), short), "is turned off"},
		"selector":  {s.Click(ctx, css("##"), short), "is not a selector"},
		"option":    {s.Select(ctx, css("[name=country]"), "Mars", short), "Indonesia, Singapore"},
		"not field": {s.Fill(ctx, css("#late"), "x", false, short), "not a field"},
		"date":      {s.Fill(ctx, css("[name=due]"), "4 March", false, short), "2026-01-31"},
		"wait":      {s.Wait(ctx, Target{Text: "never this"}, short), "never showed"},
		"key":       {s.Press(ctx, "F13"), "Enter, Tab"},
	} {
		if tc.err == nil || !strings.Contains(tc.err.Error(), tc.want) {
			t.Errorf("%s: %v, want it to say %q", name, tc.err, tc.want)
		}
	}
	must(t, s.evalOnceForTest(ctx, `document.getElementById('cover').style.display=''`))
	if err := s.Click(ctx, css("#under"), short); err == nil || !strings.Contains(err.Error(), "covered by #cover") {
		t.Errorf("covered: %v", err)
	}
}

// evalOnceForTest runs code in the page's own world, as its scripts do.
func (s *Session) evalOnceForTest(ctx context.Context, code string) error {
	return s.conn.Call(ctx, s.page, "Runtime.evaluate", object{"expression": code, "userGesture": true}, nil)
}

func TestSession_ReadsATable(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	must(t, s.Goto(t.Context(), web.srv.URL))
	rows, err := s.Table(t.Context(), css("#t"), soon)
	must(t, err)
	if fmt.Sprint(rows) != "[map[No:A-1 Total:10.00 column_3:x] map[No:A-2 Total:20.50 column_3:y]]" {
		t.Errorf("rows = %v", rows)
	}
}

func TestSession_ANewWindowOpensInThisOne(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	must(t, s.Goto(t.Context(), web.srv.URL))
	must(t, s.Click(t.Context(), css("#next"), soon))
	if _, title, err := s.Where(t.Context()); err != nil || title != "Next" {
		t.Errorf("title = %q, %v", title, err)
	}
}

// A page that is allowed must not be able to take the run anywhere else, by
// any way a page has of reaching out.
func TestSession_ReachesOnlyListedWebsites(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	ctx := t.Context()
	other := strings.Replace(web.srv.URL, "127.0.0.1", "localhost", 1)

	var blocked *BlockedError
	for name, err := range map[string]error{
		"goto": s.Goto(ctx, other+"/next"),
		"file": s.Goto(ctx, "file:///etc/hostname"),
		"data": s.Goto(ctx, "data:text/html,x"),
	} {
		if !errors.As(err, &blocked) {
			t.Errorf("%s: %v", name, err)
		}
	}
	must(t, s.Goto(ctx, web.srv.URL))
	for _, sel := range []string{"#away", "#bounce"} {
		err := s.Click(ctx, css(sel), soon)
		if !errors.As(err, &blocked) || !strings.Contains(err.Error(), "localhost") {
			t.Errorf("%s: %v", sel, err)
		}
		if _, title, _ := s.Where(ctx); title != "Shop" {
			t.Errorf("after %s the page is %q", sel, title)
		}
	}
	if err := s.Goto(ctx, web.srv.URL+"/bounce"); !errors.As(err, &blocked) {
		t.Errorf("redirect: %v", err)
	}

	must(t, s.Goto(ctx, web.srv.URL+"/sneaky"))
	must(t, s.Wait(ctx, Target{Text: "done"}, 10*time.Second))
	must(t, s.evalOnceForTest(ctx, `a.click()`))
	time.Sleep(500 * time.Millisecond)
	if web.saw("localhost") {
		t.Errorf("the other website was reached: %v", web.hits)
	}
}

// Without the proxy a browser elsewhere relies on the interception alone.
func TestSession_RemoteBrowserReachesOnlyListedWebsites(t *testing.T) {
	l := testLauncher(t)
	program, err := l.program()
	must(t, err)
	web := newSite(t)
	profile, err := os.MkdirTemp("", "hermod-far-")
	must(t, err)
	cmd := exec.CommandContext(t.Context(), program, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+profile, "about:blank")
	if l.noSandbox {
		cmd.Args = append(cmd.Args, "--no-sandbox")
	}
	stderr, err := cmd.StderrPipe()
	must(t, err)
	must(t, cmd.Start())
	found, exited := make(chan string, 1), make(chan struct{})
	go watch(cmd, stderr, found, exited)
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
		_ = os.RemoveAll(profile)
	})
	addr := regexp.MustCompile(`:\d+`).FindString(<-found)

	far := NewLauncher(func(k string) string {
		return map[string]string{EnvURL: "http://localhost" + addr, EnvMax: "2"}[k]
	})
	// Two runs share the browser and must not disturb each other.
	one, two := open(t, far, Options{}), open(t, far, Options{})
	ctx := t.Context()
	must(t, two.Goto(ctx, web.srv.URL+"/next"))
	must(t, one.Goto(ctx, web.srv.URL+"/sneaky"))
	must(t, one.Wait(ctx, Target{Text: "done"}, 10*time.Second))
	must(t, one.evalOnceForTest(ctx, `a.click()`))
	time.Sleep(500 * time.Millisecond)
	web.mu.Lock()
	hits := slices.Clone(web.hits)
	web.mu.Unlock()
	for _, h := range hits {
		if strings.Contains(h, "localhost") {
			t.Errorf("reached %s", h)
		}
	}
	if _, title, err := two.Where(ctx); err != nil || title != "Next" {
		t.Errorf("the other run shows %q, %v", title, err)
	}
}

func TestSession_HoldWritesKeepsThePageAndSendsNothing(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{NoSockets: true})
	ctx := t.Context()
	must(t, s.Goto(ctx, web.srv.URL))
	s.HoldWrites(true)
	must(t, s.Fill(ctx, css("[name=customer]"), "Grace", false, soon))

	var blocked *BlockedError
	for _, target := range []Target{{Selector: "button", Text: "Save order"}, css("#xhr")} {
		if err := s.Click(ctx, target, soon); !errors.As(err, &blocked) || !blocked.Blocked.Held {
			t.Errorf("%s: %v", target, err)
		}
	}
	if got, _ := s.Read(ctx, css("[name=customer]"), "", soon); got != "Grace" {
		t.Errorf("the form was lost: %q", got)
	}
	if web.saw("POST") {
		t.Fatalf("sent while held: %v", web.hits)
	}
	must(t, s.Goto(ctx, web.srv.URL+"/socket"))
	must(t, s.Wait(ctx, Target{Text: "no socket"}, soon))

	s.HoldWrites(false)
	must(t, s.Goto(ctx, web.srv.URL))
	must(t, s.Click(ctx, Target{Selector: "button", Text: "Save order"}, soon))
	if !web.saw("POST 127.0.0.1") {
		t.Error("not sent after the hold ended")
	}
}

func TestSession_ListedWebsiteMayUseSockets(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	must(t, s.Goto(t.Context(), web.srv.URL+"/socket"))
	must(t, s.Wait(t.Context(), Target{Text: "hello"}, soon))
}

func TestSession_AnswersDialogs(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	ctx := t.Context()
	must(t, s.Goto(ctx, web.srv.URL))
	for _, accept := range []bool{false, true} {
		s.AcceptDialogs(accept)
		must(t, s.Click(ctx, css("#ask"), soon))
		if got, _ := s.Read(ctx, css("#out"), "", soon); got != strconv.FormatBool(accept) {
			t.Errorf("accept=%v answered %q", accept, got)
		}
	}
	if d := s.TakeDialogs(); len(d) != 2 || d[0] != "Delete it?" {
		t.Errorf("dialogs = %v", d)
	}
}

func TestSession_OutlineNamesControlsAndHidesPasswords(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	ctx := t.Context()
	must(t, s.Goto(ctx, web.srv.URL))
	must(t, s.evalOnceForTest(ctx, `document.querySelector('[name=token]').type='password'`))
	must(t, s.Fill(ctx, css("[name=token]"), "hunter2", false, soon))
	o, err := s.Outline(ctx, 100, 5000)
	must(t, err)
	byName := map[string]Control{}
	for _, c := range o.Controls {
		byName[c.Name] = c
		if c.Value == "hunter2" {
			t.Error("the password is in the outline")
		}
	}
	if c := byName["Customer"]; c.Value != "old name" || c.Kind != "text" {
		t.Errorf("customer = %+v", c)
	}
	if c := byName["Country"]; len(c.Options) != 3 {
		t.Errorf("country = %+v", c)
	}
	if byName["Save order"].Selector == "" || !strings.Contains(o.Text, "A-2") || o.Title != "Shop" {
		t.Errorf("outline = %+v", o)
	}
	// Every selector it gives must lead back to one element.
	for _, c := range o.Controls {
		if c.Disabled || c.Name == "Late" {
			continue
		}
		if _, err := s.locate(ctx, css(c.Selector), soon); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
	}
}

func TestSession_ScreenshotIsAJPEG(t *testing.T) {
	web := newSite(t)
	s := open(t, testLauncher(t), Options{})
	must(t, s.Goto(t.Context(), web.srv.URL))
	shot, err := s.Screenshot(t.Context())
	must(t, err)
	if !strings.HasPrefix(shot, "data:image/jpeg;base64,/9j/") || len(shot) > 400_000 {
		t.Errorf("screenshot is %d bytes: %.40s", len(shot), shot)
	}
}

func TestLauncher_LeavesNothingBehindAndCountsRuns(t *testing.T) {
	testLauncher(t)
	// Short, because Chrome puts a socket in it and a socket's path is bounded.
	tmp, err := os.MkdirTemp("", "hb")
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	l := NewLauncher(func(k string) string {
		if k == EnvMax {
			return "1"
		}
		return os.Getenv(k)
	})
	hosts, _ := ParseHosts([]string{"127.0.0.1"})
	s, err := l.Open(t.Context(), Options{Hosts: hosts})
	must(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := l.Open(ctx, Options{Hosts: hosts}); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), EnvMax) {
		t.Errorf("a second run: %v", err)
	}
	s.Close()
	s.Close()
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("left behind %v", left)
	}
	s, err = l.Open(t.Context(), Options{Hosts: hosts})
	must(t, err)
	s.Close()
}

func TestLauncher_SaysWhatIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	l := NewLauncher(func(string) string { return "" })
	for _, p := range installedAt(runtime.GOOS) {
		if _, err := os.Stat(p); err == nil {
			t.Skip("a browser is installed off the PATH")
		}
	}
	if err := l.Available(); !errors.Is(err, ErrNoBrowser) {
		t.Errorf("Available() = %v", err)
	}
	bad := NewLauncher(func(k string) string { return map[string]string{EnvPath: "/no/such/chrome"}[k] })
	if err := bad.Available(); err == nil || !strings.Contains(err.Error(), EnvPath) {
		t.Errorf("Available() = %v", err)
	}
}

func TestBrowserEnv_KeepsHermodsSecretsOut(t *testing.T) {
	t.Setenv("HERMOD_MASTER_KEY", "very-secret")
	for _, kv := range browserEnv("/p") {
		if strings.Contains(kv, "HERMOD") || strings.Contains(kv, "very-secret") {
			t.Errorf("the browser inherits %s", kv)
		}
	}
}
