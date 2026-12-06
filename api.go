package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const apiVersion = "1"

type apiHandle struct {
	Addr string
	srv  *http.Server
	ln   net.Listener
	Err  error
}

func (h *apiHandle) Close() error {
	if h == nil || h.srv == nil {
		return nil
	}
	return h.srv.Close()
}

type apiServer struct {
	adbPath string
	token   string
}

func newAPIHandler(adbPath string) http.Handler {
	return &apiServer{adbPath: adbPath, token: os.Getenv("TESTMASTER_API_TOKEN")}
}

// startAPI listens on addr. An empty addr defaults to 127.0.0.1:8765.
func startAPI(addr, adbPath string) *apiHandle {
	if addr == "" {
		addr = "127.0.0.1:8765"
	}
	h := &apiHandle{}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		h.Err = err
		return h
	}
	h.ln = ln
	h.Addr = ln.Addr().String()
	h.srv = &http.Server{Handler: newAPIHandler(adbPath), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		_ = h.srv.Serve(ln)
	}()
	return h
}

// startAPIAuto tries 8765..8769 so the desktop app can always expose an API.
func startAPIAuto(adbPath string) *apiHandle {
	var last *apiHandle
	for port := 8765; port <= 8769; port++ {
		h := startAPI(fmt.Sprintf("127.0.0.1:%d", port), adbPath)
		if h.Err == nil {
			return h
		}
		last = h
	}
	return last
}

func serveAPI(addr, adbPath string) error {
	h := startAPI(addr, adbPath)
	if h.Err != nil {
		return h.Err
	}
	fmt.Printf("TestMaster control API on http://%s/v1/health\n", h.Addr)
	select {}
}

func (s *apiServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if s.token != "" && r.Header.Get("Authorization") != "Bearer "+s.token {
		writeAPIError(w, http.StatusUnauthorized, "missing or invalid bearer token")
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/" || path == "/v1":
		writeJSON(w, http.StatusOK, map[string]any{
			"name":    "TestMaster control API",
			"version": apiVersion,
			"endpoints": []string{
				"GET /v1/health", "GET /v1/devices", "GET /v1/screenshot?serial=",
				"GET /v1/hierarchy?serial=", "GET /v1/ocr?serial=", "POST /v1/tap", "POST /v1/swipe",
				"POST /v1/input", "POST /v1/key", "POST /v1/launch", "POST /v1/stop",
				"POST /v1/flow?appId=&serial=",
			},
		})
	case path == "/v1/health":
		devices, err := s.client("").Devices()
		status := "ok"
		msg := ""
		if err != nil {
			status, msg = "degraded", err.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": err == nil, "status": status, "adb": s.adbPath, "devices": devices, "error": msg,
		})
	case path == "/v1/devices":
		devices, err := s.client("").Devices()
		if err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
	case path == "/v1/screenshot":
		c := s.client(r.URL.Query().Get("serial"))
		raw, _, err := c.Screenshot()
		if err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
	case path == "/v1/hierarchy":
		c := s.client(r.URL.Query().Get("serial"))
		h, err := c.Hierarchy()
		if err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, h)
	case path == "/v1/ocr":
		c := s.client(r.URL.Query().Get("serial"))
		raw, _, err := c.Screenshot()
		if err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		res, err := runOCR(raw)
		if err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	case path == "/v1/tap":
		var req struct {
			Serial string `json:"serial"`
			X      int    `json:"x"`
			Y      int    `json:"y"`
			Point  string `json:"point"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		c := s.client(req.Serial)
		x, y := req.X, req.Y
		if req.Point != "" {
			iw, ih, err := c.ScreenSize()
			if err != nil {
				writeAPIError(w, http.StatusServiceUnavailable, err.Error())
				return
			}
			x, y, err = parsePoint(req.Point, iw, ih)
			if err != nil {
				writeAPIError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if err := c.Tap(x, y); err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "x": x, "y": y})
	case path == "/v1/swipe":
		var req struct {
			Serial     string `json:"serial"`
			X1         int    `json:"x1"`
			Y1         int    `json:"y1"`
			X2         int    `json:"x2"`
			Y2         int    `json:"y2"`
			DurationMS int    `json:"durationMs"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if err := s.client(req.Serial).Swipe(req.X1, req.Y1, req.X2, req.Y2, req.DurationMS); err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == "/v1/input":
		var req struct {
			Serial string `json:"serial"`
			Text   string `json:"text"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if err := s.client(req.Serial).InputText(req.Text); err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == "/v1/key":
		var req struct {
			Serial string `json:"serial"`
			Key    string `json:"key"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if err := s.client(req.Serial).Key(req.Key); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == "/v1/launch":
		var req struct {
			Serial string `json:"serial"`
			AppID  string `json:"appId"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if err := s.client(req.Serial).Launch(req.AppID); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == "/v1/stop":
		var req struct {
			Serial string `json:"serial"`
			AppID  string `json:"appId"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if err := s.client(req.Serial).Stop(req.AppID); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == "/v1/flow":
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "POST only")
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		f, err := parseFlowYAML(raw)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		serial := r.URL.Query().Get("serial")
		appID := r.URL.Query().Get("appId")
		if appID == "" {
			appID = f.AppID
		}
		c := s.client(serial)
		dir := reportDir(filepath.Join("artifacts", "api"), f.Name)
		rep := runADBFlow(c, f.Steps, runOptions{
			FlowName: f.Name, AppID: appID, Device: serial,
			ShotDir: dir, Shots: true,
		})
		_ = writeRunReport(rep, dir)
		status := http.StatusOK
		if rep.Status != "PASS" {
			status = http.StatusUnprocessableEntity
		}
		writeJSON(w, status, rep)
	default:
		writeAPIError(w, http.StatusNotFound, "unknown endpoint; see GET /v1")
	}
}

func (s *apiServer) client(serial string) *adbClient {
	return &adbClient{Path: s.adbPath, Serial: serial}
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "status": status})
}
