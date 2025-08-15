package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const (
	bodyLimitClient     = 1 << 20  // 1 MiB for incoming API bodies
	bodyLimitUpstream   = 16 * 1024
	stepTimeout         = 5 * time.Second
	connectTimeout      = 2 * time.Second
	readTimeout         = 3 * time.Second
	latencySampleSize   = 1024
	statsQueryBodyLimit = 64 << 10 // 64 KiB for config/control
)

var defaultTargets = []string{"go-service", "python-service", "java-service"}

type Config struct {
	Users       int      `json:"users"`
	RPS         float64  `json:"rps"`
	Randomness  float64  `json:"randomness"` // 0..1
	Actions     []string `json:"actions"`
	Targets     []string `json:"targets"`
	JitterMS    int      `json:"jitter_ms"`
	PayloadBytes int     `json:"payload_bytes"`
}

type StepResult struct {
	Service    string                 `json:"service"`
	Status     int                    `json:"status"`
	DurationMS int64                  `json:"duration_ms"`
	Body       map[string]interface{} `json:"body,omitempty"`
	Error      map[string]string      `json:"error,omitempty"`
}

type RunRequest struct {
	Mode        string                 `json:"mode"`
	Steps       []string               `json:"steps,omitempty"`
	Payload     map[string]interface{} `json:"payload,omitempty"`
	DelayMS     *int                   `json:"delay_ms,omitempty"`
	StopOnError *bool                  `json:"stop_on_error,omitempty"`
}

type RunResponse struct {
	Ok        bool         `json:"ok"`
	Service   string       `json:"service"`
	RequestID string       `json:"request_id"`
	Results   []StepResult `json:"results"`
	TotalMS   int64        `json:"total_ms"`
}

type ErrorResp struct {
	Ok      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Stats structures
type serviceStats struct {
	sync.Mutex
	Sent     uint64
	OK       uint64
	Latencies []int64 // circular buffer
	pos      int
	count    int
}

func (s *serviceStats) addLatency(v int64) {
	s.Lock()
	defer s.Unlock()
	if s.Latencies == nil {
		s.Latencies = make([]int64, latencySampleSize)
	}
	s.Latencies[s.pos] = v
	s.pos = (s.pos + 1) % latencySampleSize
	if s.count < latencySampleSize {
		s.count++
	}
}

func (s *serviceStats) snapshot() (sent uint64, ok uint64, avg float64, p50, p95 float64) {
	s.Lock()
	defer s.Unlock()
	sent = s.Sent
	ok = s.OK
	if s.count == 0 {
		return
	}
	tmp := make([]int64, s.count)
	copy(tmp, s.Latencies[:s.count])
	sort.Slice(tmp, func(i, j int) bool { return tmp[i] < tmp[j] })
	var sum int64
	for _, v := range tmp {
		sum += v
	}
	avg = float64(sum) / float64(len(tmp))
	p50 = float64(tmp[int(math.Floor(0.5*float64(len(tmp))))])
	p95 = float64(tmp[int(math.Floor(0.95*float64(len(tmp))))])
	return
}

type Stats struct {
	sync.RWMutex
	StartTime    time.Time
	Running      bool
	SentRequests uint64
	OkResponses  uint64
	ErrorsByCode map[string]uint64
	PerService   map[string]*serviceStats
}

func NewStats() *Stats {
	return &Stats{
		StartTime:    time.Now().UTC(),
		ErrorsByCode: make(map[string]uint64),
		PerService:   make(map[string]*serviceStats),
	}
}

func (st *Stats) reset() {
	st.Lock()
	defer st.Unlock()
	st.StartTime = time.Now().UTC()
	st.Running = false
	atomic.StoreUint64(&st.SentRequests, 0)
	atomic.StoreUint64(&st.OkResponses, 0)
	st.ErrorsByCode = make(map[string]uint64)
	st.PerService = make(map[string]*serviceStats)
}

func (st *Stats) ensureService(svc string) *serviceStats {
	st.Lock()
	defer st.Unlock()
	if st.PerService[svc] == nil {
		st.PerService[svc] = &serviceStats{}
	}
	return st.PerService[svc]
}

// Global config and stats
var (
	cfgMu   sync.RWMutex
	cfg     = Config{
		Users:       1,
		RPS:         0,
		Randomness:  0.0,
		Actions:     []string{"ping"},
		Targets:     defaultTargets,
		JitterMS:    0,
		PayloadBytes: 0,
	}
	stats = NewStats()

	// Generator control
	genMu    sync.Mutex
	genCtx   context.Context
	genCancel context.CancelFunc
	genWg    sync.WaitGroup
	genState atomic.Value // bool: running

	// rate-limited stderr for generator errors
	lastErrMu sync.Mutex
	lastErrAt time.Time
)

func init() {
	rand.Seed(time.Now().UnixNano())
	genState.Store(false)
}

// utility functions

func nowTs() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func logIncoming(r *http.Request, reqID string, status int, start time.Time, msg string) {
	lat := time.Since(start).Milliseconds()
	ts := nowTs()
	line := fmt.Sprintf("%s INFO emulator %s %s %d %d req_id=%s msg=%s", ts, r.Method, r.URL.Path, status, lat, reqID, msg)
	fmt.Println(line)
	if status >= 500 {
		errLine := fmt.Sprintf("%s ERROR emulator %s %s %d %d req_id=%s msg=%s", ts, r.Method, r.URL.Path, status, lat, reqID, msg)
		fmt.Fprintln(os.Stderr, errLine)
	}
}

// Background generator

func startGeneratorIfNeeded() {
	genMu.Lock()
	defer genMu.Unlock()
	if genState.Load().(bool) {
		// already running
		return
	}
	genCtx, genCancel = context.WithCancel(context.Background())
	genState.Store(true)
	stats.Lock()
	stats.Running = true
	stats.Unlock()
	genWg.Add(1)
	go generatorManager(genCtx)
}

func stopGenerator() {
	genMu.Lock()
	if genCancel != nil {
		genCancel()
		genCancel = nil
	}
	genState.Store(false)
	genMu.Unlock()
	// wait for manager
	genWg.Wait()
	stats.Lock()
	stats.Running = false
	stats.Unlock()
}

func generatorManager(ctx context.Context) {
	defer genWg.Done()
	// read current config
	cfgMu.RLock()
	localCfg := cfg
	cfgMu.RUnlock()

	if localCfg.Users <= 0 {
		localCfg.Users = 1
	}

	// spawn user goroutines
	var userWg sync.WaitGroup
	userCtx, userCancel := context.WithCancel(ctx)
	defer func() {
		userCancel()
		userWg.Wait()
	}()

	// create http client
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   connectTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout: 2 * time.Second,
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   stepTimeout,
	}

	// per-user spawn
	for i := 0; i < localCfg.Users; i++ {
		userWg.Add(1)
		go func(uid int) {
			defer userWg.Done()
			userLoop(userCtx, uid, client)
		}(i)
	}

	// wait until context cancelled
	<-ctx.Done()
}

func userLoop(ctx context.Context, uid int, client *http.Client) {
	for {
		// snapshot config
		cfgMu.RLock()
		localCfg := cfg
		cfgMu.RUnlock()

		// compute per-user interval
		var sleepDur time.Duration
		if localCfg.RPS <= 0 {
			// sleep long
			sleepDur = time.Hour
		} else {
			perUserRate := localCfg.RPS / float64(localCfg.Users)
			if perUserRate <= 0 {
				sleepDur = time.Hour
			} else {
				meanIntervalSec := 1.0 / perUserRate
				// fixed interval
				fixed := meanIntervalSec
				// exponential sample mean
				exp := rand.ExpFloat64() * meanIntervalSec
				r := localCfg.Randomness
				interval := (1.0-r)*fixed + r*exp
				// jitter
				jitter := 0.0
				if localCfg.JitterMS > 0 {
					jitter = float64(rand.Intn(localCfg.JitterMS+1)) / 1000.0
				}
				total := interval + jitter
				if total < 0 {
					total = 0
				}
				sleepDur = time.Duration(total * float64(time.Second))
			}
		}

		// Sleep but also respond to ctx cancellation
		select {
		case <-ctx.Done():
			return
		case <-time.After(sleepDur):
		}

		// pick action and target
		if len(localCfg.Targets) == 0 || len(localCfg.Actions) == 0 {
			// nothing to do
			continue
		}
		action := localCfg.Actions[rand.Intn(len(localCfg.Actions))]
		target := localCfg.Targets[rand.Intn(len(localCfg.Targets))]

		// build payload
		payload := map[string]interface{}{}
		if localCfg.PayloadBytes > 0 {
			n := localCfg.PayloadBytes
			if n > 1000000 {
				n = 1000000
			}
			// simple repeated 'a' string
			payload["blob"] = strings.Repeat("a", n)
		}

		// build request body
		reqBody := map[string]interface{}{
			"user_id": "emulator",
			"action":  action,
		}
		if len(payload) > 0 {
			reqBody["payload"] = payload
		}
		// no delay_ms for background generator (could be set from config if desired)

		bs, _ := json.Marshal(reqBody)
		reqID := uuid.New().String()
		upURL := fmt.Sprintf("http://%s:8080/v1/process", target)

		// perform request with context
		stepStart := time.Now()
		ctxReq, cancel := context.WithTimeout(ctx, stepTimeout)
		req, err := http.NewRequestWithContext(ctxReq, "POST", upURL, bytes.NewReader(bs))
		if err != nil {
			cancel()
			rateLimitedStderr(fmt.Sprintf("request create error: %v", err))
			updateErrorStats("UPSTREAM_ERROR")
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Request-ID", reqID)

		atomic.AddUint64(&stats.SentRequests, 1)
		ssvc := stats.ensureService(target)
		atomic.AddUint64(&ssvc.Sent, 1)

		resp, err := client.Do(req)
		cancel()
		duration := time.Since(stepStart).Milliseconds()
		if err != nil {
			// timeout or unreachable
			if isTimeoutErr(err) {
				updateErrorStats("UPSTREAM_TIMEOUT")
				rateLimitedStderr(fmt.Sprintf("upstream timeout %s -> %v", target, err))
			} else {
				updateErrorStats("UPSTREAM_UNREACHABLE")
				rateLimitedStderr(fmt.Sprintf("upstream unreachable %s -> %v", target, err))
			}
			// record latency sample but no ok
			ssvc.addLatency(duration)
			continue
		}
		// read limited body
		limited := io.LimitReader(resp.Body, bodyLimitUpstream)
		bodyB, _ := io.ReadAll(limited)
		var parsed map[string]interface{}
		_ = json.Unmarshal(bodyB, &parsed)
		_ = resp.Body.Close()

		// update stats
		ssvc.addLatency(duration)
		atomic.AddUint64(&stats.SentRequests, 0) // already incremented above
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			atomic.AddUint64(&stats.OkResponses, 1)
			atomic.AddUint64(&ssvc.OK, 1)
		} else if resp.StatusCode >= 500 {
			// record as upstream 5xx
			updateErrorStats("UPSTREAM_5XX")
		}
		// continue
	}
}

func updateErrorStats(code string) {
	stats.Lock()
	defer stats.Unlock()
	stats.ErrorsByCode[code]++
}

func rateLimitedStderr(msg string) {
	lastErrMu.Lock()
	defer lastErrMu.Unlock()
	now := time.Now()
	if now.Sub(lastErrAt) < time.Second {
		return
	}
	lastErrAt = now
	fmt.Fprintln(os.Stderr, nowTs()+" "+msg)
}

// isTimeoutErr checks common timeout messages and net.Error
func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	if strings.Contains(err.Error(), "Client.Timeout") || strings.Contains(err.Error(), "timeout") {
		return true
	}
	return false
}

// HTTP handlers and management

func handleHealth(w http.ResponseWriter, r *http.Request) {
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	start := time.Now()
	w.Header().Set("X-Request-ID", reqID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "emulator", "ts": nowTs()})
	logIncoming(r, reqID, http.StatusOK, start, "ok")
}

func handleRun(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	w.Header().Set("X-Request-ID", reqID)

	// Keep existing behavior: run one-off orchestration
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimitClient)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", "unable to read body", "validation_error")
		return
	}
	var runReq RunRequest
	if err := json.Unmarshal(body, &runReq); err != nil {
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", "invalid json", "validation_error")
		return
	}
	// reuse earlier logic from simple run: call targets per steps
	// For brevity reuse a simplified sequential behavior: call each step against its named service
	steps := runReq.Steps
	if len(steps) == 0 {
		steps = defaultTargets
	}
	// validate steps
	validSet := map[string]bool{"go": true, "python": true, "java": true}
	results := make([]StepResult, 0, len(steps))
	startAll := time.Now()
	allFailed := true

	for _, s := range steps {
		if !validSet[s] {
			results = append(results, StepResult{Service: s, Status: 0, DurationMS: 0, Error: map[string]string{"code": "BAD_STEP", "message": "invalid step"}})
			continue
		}
		target := s
		upURL := fmt.Sprintf("http://%s:8080/v1/process", map[string]string{"go": "go-service", "python": "python-service", "java": "java-service"}[s])
		// build body
		reqBody := map[string]interface{}{"user_id": "emulator", "action": s}
		if runReq.Payload != nil {
			reqBody["payload"] = runReq.Payload
		}
		if runReq.DelayMS != nil {
			reqBody["delay_ms"] = *runReq.DelayMS
		}
		bs, _ := json.Marshal(reqBody)
		reqIDUp := r.Header.Get("X-Request-ID")
		if reqIDUp == "" {
			reqIDUp = uuid.New().String()
		}
		// do request
		stepStart := time.Now()
		ctxReq, cancel := context.WithTimeout(context.Background(), stepTimeout)
		reqUp, _ := http.NewRequestWithContext(ctxReq, "POST", upURL, bytes.NewReader(bs))
		reqUp.Header.Set("Content-Type", "application/json")
		reqUp.Header.Set("X-Request-ID", reqIDUp)
		client := &http.Client{Timeout: stepTimeout}
		resp, err := client.Do(reqUp)
		cancel()
		duration := time.Since(stepStart).Milliseconds()
		if err != nil {
			results = append(results, StepResult{Service: target, Status: 599, DurationMS: duration, Error: map[string]string{"code": "UPSTREAM_ERROR", "message": err.Error()}})
			continue
		}
		bb, _ := io.ReadAll(io.LimitReader(resp.Body, bodyLimitUpstream))
		var parsed map[string]interface{}
		_ = json.Unmarshal(bb, &parsed)
		resp.Body.Close()
		rsl := StepResult{Service: target, Status: resp.StatusCode, DurationMS: duration}
		if parsed != nil && len(parsed) > 0 {
			rsl.Body = parsed
		}
		if resp.StatusCode >= 500 {
			rsl.Error = map[string]string{"code": "UPSTREAM_5XX", "message": http.StatusText(resp.StatusCode)}
		} else {
			allFailed = false
		}
		results = append(results, rsl)
	}

	totalMS := time.Since(startAll).Milliseconds()
	if allFailed {
		resp := RunResponse{Ok: false, Service: "emulator", RequestID: reqID, Results: results, TotalMS: totalMS}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(resp)
		logIncoming(r, reqID, http.StatusBadGateway, start, "upstream_error")
		return
	}
	resp := RunResponse{Ok: true, Service: "emulator", RequestID: reqID, Results: results, TotalMS: totalMS}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
	logIncoming(r, reqID, http.StatusOK, start, "ok")
}

func writeErrorAndLog(w http.ResponseWriter, r *http.Request, reqID string, start time.Time, status int, code, message, logMsg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-ID", reqID)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResp{Ok: false, Code: code, Message: message})
	logIncoming(r, reqID, status, start, logMsg)
}

// Config and control handlers

func handleGetConfig(w http.ResponseWriter, r *http.Request) {
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	start := time.Now()
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	writeJSON(w, http.StatusOK, cfg)
	logIncoming(r, reqID, http.StatusOK, start, "ok")
}

func validateAndApplyConfig(newCfg Config) error {
	if newCfg.Users < 1 {
		return fmt.Errorf("users must be >=1")
	}
	if newCfg.RPS < 0 {
		return fmt.Errorf("rps must be >=0")
	}
	if newCfg.Randomness < 0 || newCfg.Randomness > 1 {
		return fmt.Errorf("randomness must be in [0,1]")
	}
	if newCfg.JitterMS < 0 {
		return fmt.Errorf("jitter_ms must be >=0")
	}
	if newCfg.PayloadBytes < 0 {
		return fmt.Errorf("payload_bytes must be >=0")
	}
	// validate targets
	if len(newCfg.Targets) == 0 {
		newCfg.Targets = defaultTargets
	}
	for _, t := range newCfg.Targets {
		if t != "go-service" && t != "python-service" && t != "java-service" {
			return fmt.Errorf("invalid target: %s", t)
		}
	}
	// actions
	if len(newCfg.Actions) == 0 {
		newCfg.Actions = []string{"ping"}
	}
	return nil
}

func handlePostConfig(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	w.Header().Set("X-Request-ID", reqID)
	r.Body = http.MaxBytesReader(w, r.Body, statsQueryBodyLimit)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", "unable to read body", "validation_error")
		return
	}
	var newCfg Config
	if err := json.Unmarshal(body, &newCfg); err != nil {
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", "invalid json", "validation_error")
		return
	}
	if err := validateAndApplyConfig(newCfg); err != nil {
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", err.Error(), "validation_error")
		return
	}
	// apply atomically
	cfgMu.Lock()
	cfg = newCfg
	cfgMu.Unlock()

	// restart generator if running
	if genState.Load().(bool) {
		stopGenerator()
		startGeneratorIfNeeded()
	}

	writeJSON(w, http.StatusOK, cfg)
	logIncoming(r, reqID, http.StatusOK, start, "ok")
}

func handlePostControl(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	w.Header().Set("X-Request-ID", reqID)
	r.Body = http.MaxBytesReader(w, r.Body, statsQueryBodyLimit)
	var body struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", "invalid json", "validation_error")
		return
	}
	switch body.State {
	case "start":
		// restart generator if running
		startGeneratorIfNeeded()
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "state": "running"})
		logIncoming(r, reqID, http.StatusOK, start, "ok")
	case "stop":
		stopGenerator()
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "state": "stopped"})
		logIncoming(r, reqID, http.StatusOK, start, "ok")
	case "reset_stats":
		stats.reset()
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "state": "stopped"})
		logIncoming(r, reqID, http.StatusOK, start, "ok")
	default:
		writeErrorAndLog(w, r, reqID, start, http.StatusBadRequest, "BAD_REQUEST", "invalid state", "validation_error")
	}
}

func handleGetStats(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	w.Header().Set("X-Request-ID", reqID)

	stats.RLock()
	uptime := time.Since(stats.StartTime).Seconds()
	running := stats.Running
	sent := atomic.LoadUint64(&stats.SentRequests)
	ok := atomic.LoadUint64(&stats.OkResponses)
	errorsCopy := make(map[string]uint64)
	for k, v := range stats.ErrorsByCode {
		errorsCopy[k] = v
	}
	perService := make(map[string]map[string]interface{})
	for name, ss := range stats.PerService {
		sentS, okS, avg, p50, p95 := ss.snapshot()
		perService[name] = map[string]interface{}{
			"sent":      sentS,
			"ok":        okS,
			"avg_ms":    avg,
			"p50_ms":    p50,
			"p95_ms":    p95,
		}
	}
	stats.RUnlock()

	resp := map[string]interface{}{
		"start_time": stats.StartTime.Format(time.RFC3339),
		"uptime_s":   int(uptime),
		"running":    running,
		"sent_requests": sent,
		"ok_responses":  ok,
		"errors_by_code": errorsCopy,
		"per_service":    perService,
	}
	writeJSON(w, http.StatusOK, resp)
	logIncoming(r, reqID, http.StatusOK, start, "ok")
}

// Serve static UI
func serveStatic(root string) http.Handler {
	fs := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// serve index for root
		if r.URL.Path == "/" || r.URL.Path == "" {
			http.ServeFile(w, r, root+"/index.html")
			return
		}
		fs.ServeHTTP(w, r)
	})
}

// main
func main() {
	service := os.Getenv("SERVICE_NAME")
	if service == "" {
		service = "emulator"
	}
	listen := os.Getenv("LISTEN_ADDR")
	if listen == "" {
		listen = ":8080"
	}
	addr := listen
	if !strings.Contains(listen, ":") {
		addr = ":" + listen
	}

	// routes
	http.HandleFunc("/v1/health", handleHealth)
	http.HandleFunc("/v1/run", handleRun)
	http.HandleFunc("/v1/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			handleGetConfig(w, r)
			return
		}
		if r.Method == "POST" {
			handlePostConfig(w, r)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})
	http.HandleFunc("/v1/control", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			handlePostControl(w, r)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})
	http.HandleFunc("/v1/stats", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			handleGetStats(w, r)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})

	// serve static UI from ./static
	staticRoot := "./static"
	http.Handle("/", serveStatic(staticRoot))

	fmt.Printf("%s INFO %s STARTUP / %s msg=started\n", nowTs(), service, listen)

	// graceful shutdown on SIGTERM
	srv := &http.Server{Addr: addr}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-quit
		// stop generator
		stopGenerator()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "%s ERROR %s STARTUP / %s msg=%s\n", nowTs(), service, listen, err.Error())
		os.Exit(1)
	}
}
