package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go.bug.st/serial"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var index []byte

type App struct {
	mu          sync.Mutex
	store       *Store
	session     *Session
	cfg         Config
	token, host string
	stop        chan struct{}
	once        sync.Once
	pages       pageTracker
	timerCancel context.CancelFunc
	timerDone   chan struct{}
	timerState  string
	autoUpdate  bool
	prefPath    string
}

func defaultConfig() Config {
	return Config{Protocol: "TCP", Link: "TCP", Host: "127.0.0.1", Port: 1502, Baud: 9600, DataBits: 8, Parity: "Even", StopBits: 1, Units: []int{1}}
}
func newApp() *App {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	a := &App{store: newStore(), cfg: defaultConfig(), token: hex.EncodeToString(b), stop: make(chan struct{}), autoUpdate: true}
	if d, e := os.UserConfigDir(); e == nil {
		a.prefPath = filepath.Join(d, "ModbusStudio", "update.json")
		if raw, e := os.ReadFile(a.prefPath); e == nil && len(raw) < 4096 {
			var v struct {
				Auto bool `json:"auto"`
			}
			if json.Unmarshal(raw, &v) == nil {
				a.autoUpdate = v.Auto
			}
		}
	}
	return a
}
func respond(w http.ResponseWriter, data any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(data)
}
func parse(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 96<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return fmt.Errorf("参数或文件格式错误: %v", e)
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("存在多余内容")
	}
	return nil
}
func (a *App) ids() []int {
	a.store.mu.RLock()
	defer a.store.mu.RUnlock()
	ids := make([]int, 0, len(a.store.units))
	for id := range a.store.units {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	return ids
}
func (a *App) info() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := map[string]any{"version": version, "autoUpdate": a.autoUpdate, "running": false, "config": a.cfg, "units": a.ids(), "online": 0, "rx": 0, "tx": 0, "errors": 0, "logs": []LogEntry{}, "timer": a.timerState}
	if s := a.session; s != nil {
		m["running"] = !s.stopped.Load()
		m["endpoint"] = s.endpoint
		m["online"] = s.online.Load()
		m["rx"] = s.rx.Load()
		m["tx"] = s.tx.Load()
		m["errors"] = s.err.Load()
		s.logsMu.Lock()
		m["logs"] = append([]LogEntry{}, s.logs...)
		s.logsMu.Unlock()
	}
	return m
}
func (a *App) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'")
	if r.Host != a.host {
		http.Error(w, "invalid host", 403)
		return
	}
	if r.URL.Path == "/" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Local-Token")), []byte(a.token)) != 1 {
		http.Error(w, "unauthorized", 403)
		return
	}
	select {
	case <-a.stop:
		http.Error(w, "application exiting", http.StatusServiceUnavailable)
		return
	default:
	}
	p := r.URL.Path
	if r.Method == "GET" {
		switch p {
		case "/api/page":
			a.pageConnection(w, r)
			return
		case "/api/update/check":
			v, _, e := latestRelease(r.Context(), updateClient(), version)
			respond(w, v, e)
			return
		case "/api/status":
			respond(w, a.info(), nil)
			return
		case "/api/ports":
			v, e := serial.GetPortsList()
			respond(w, v, e)
			return
		case "/api/export":
			respond(w, a.store.snapshot(), nil)
			return
		}
	}
	if r.Method != "POST" {
		http.Error(w, "not found", 404)
		return
	}
	ok := map[string]bool{"ok": true}
	var e error
	switch p {
	case "/api/update/preference":
		var v struct {
			Auto bool `json:"auto"`
		}
		if e = parse(w, r, &v); e == nil {
			a.mu.Lock()
			e = a.savePreference(v.Auto)
			a.mu.Unlock()
		}
	case "/api/update/download":
		var q struct {
			Latest string `json:"latest"`
			Digest string `json:"digest"`
		}
		if e = parse(w, r, &q); e != nil {
			respond(w, nil, e)
			return
		}
		v, b, e := verifiedDownload(r.Context(), updateClient(), q.Latest, q.Digest)
		if e != nil {
			respond(w, nil, e)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename="+v.Asset)
		w.Header().Set("Content-Length", fmt.Sprint(len(b)))
		_, _ = w.Write(b)
		return
	case "/api/start":
		var c Config
		if e = parse(w, r, &c); e == nil {
			a.mu.Lock()
			if a.session != nil && !a.session.stopped.Load() {
				e = fmt.Errorf("请先停止现有监听")
			} else {
				if a.session != nil {
					a.session.stop()
					a.session = nil
				}
				var s *Session
				a.stopTimer()
				s, e = startSession(a.store, c)
				if e == nil {
					a.session = s
					a.cfg = c
				}
			}
			a.mu.Unlock()
		}
	case "/api/stop":
		a.mu.Lock()
		if a.session != nil {
			a.session.stop()
		}
		a.mu.Unlock()
	case "/api/timer/start":
		var t struct {
			Request  ValueRequest `json:"request"`
			Interval int          `json:"interval"`
		}
		if e = parse(w, r, &t); e == nil {
			a.mu.Lock()
			e = a.startTimer(t.Request, t.Interval)
			a.mu.Unlock()
		}
	case "/api/timer/stop":
		a.mu.Lock()
		a.stopTimer()
		a.mu.Unlock()
	case "/api/units":
		var ids []int
		if e = parse(w, r, &ids); e == nil {
			a.mu.Lock()
			if a.session != nil && !a.session.stopped.Load() {
				e = fmt.Errorf("先停止再修改站号")
			} else {
				a.stopTimer()
				e = a.store.configure(ids)
				if e == nil {
					a.cfg.Units = ids
				}
			}
			a.mu.Unlock()
		}
	case "/api/read", "/api/write":
		var q ValueRequest
		if e = parse(w, r, &q); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := a.store.value(q, p == "/api/write")
		respond(w, v, e)
		return
	case "/api/import":
		var s Snapshot
		if e = parse(w, r, &s); e == nil {
			a.mu.Lock()
			if a.session != nil && !a.session.stopped.Load() {
				e = fmt.Errorf("先停止监听再导入")
			} else {
				a.stopTimer()
				e = a.store.restore(s)
				if e == nil {
					a.cfg.Units = a.ids()
				}
			}
			a.mu.Unlock()
		}
	case "/api/clearlog":
		a.mu.Lock()
		if s := a.session; s != nil {
			s.logsMu.Lock()
			s.logs = nil
			s.logsMu.Unlock()
		}
		a.mu.Unlock()
	case "/api/exit":
		a.requestStop()
	default:
		http.Error(w, "not found", 404)
		return
	}
	respond(w, ok, e)
}

// Timer runs in the service and is stopped during application shutdown.
func (a *App) savePreference(auto bool) error {
	if a.prefPath == "" {
		return fmt.Errorf("无法确定设置目录")
	}
	if e := os.MkdirAll(filepath.Dir(a.prefPath), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(a.prefPath), "update-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	if e = enc.Encode(map[string]bool{"auto": auto}); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), a.prefPath); e != nil {
		return e
	}
	a.autoUpdate = auto
	return nil
}
func (a *App) startTimer(q ValueRequest, ms int) error {
	if a.timerCancel != nil {
		return fmt.Errorf("定时写入已运行")
	}
	if ms < 100 || ms > 3600000 {
		return fmt.Errorf("间隔必须为 100–3600000 毫秒")
	}
	if _, e := a.store.value(q, true); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.timerCancel = cancel
	a.timerDone = done
	a.timerState = fmt.Sprintf("运行中：从站 %d / %s / 地址 %d / %d ms", q.Unit, q.Area, q.Address, ms)
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Duration(ms) * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, e := a.store.value(q, true); e != nil {
					return
				}
			}
		}
	}()
	return nil
}
func (a *App) stopTimer() {
	if a.timerCancel != nil {
		a.timerCancel()
		<-a.timerDone
		a.timerCancel = nil
		a.timerDone = nil
	}
	a.timerState = ""
}
func launch(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}
func main() {
	headless := flag.Bool("headless", false, "不自动打开浏览器")
	exitWithPage := flag.Bool("exit-with-page", false, "无界面模式也跟随网页生命周期（用于验收）")
	addr := flag.String("ui", "127.0.0.1:0", "本地管理界面地址（仅回环）")
	flag.Parse()
	if h, _, e := net.SplitHostPort(*addr); e != nil || h != "127.0.0.1" {
		log.Fatal("管理界面仅允许 127.0.0.1")
	}
	l, e := net.Listen("tcp", *addr)
	if e != nil {
		log.Fatal(e)
	}
	app := newApp()
	app.host = l.Addr().String()
	srv := &http.Server{Handler: http.HandlerFunc(app.serve), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	url := "http://" + app.host + "/#" + app.token
	if !*headless || *exitWithPage {
		go app.watchPages()
	}
	if *headless {
		fmt.Println(url)
	} else {
		if e = launch(url); e != nil {
			fmt.Println("请打开", url)
			if runtime.GOOS == "windows" {
				_ = os.WriteFile("ModbusSimulator-url.txt", []byte(url), 0600)
			}
		}
	}
	go func() {
		if e := srv.Serve(l); e != nil && !strings.Contains(e.Error(), "Server closed") {
			log.Print(e)
			app.requestStop()
		}
	}()
	<-app.stop
	time.Sleep(150 * time.Millisecond)
	_ = srv.Close()
	app.mu.Lock()
	app.stopTimer()
	if app.session != nil {
		app.session.stop()
	}
	app.mu.Unlock()
}
