package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/example/liveshift/internal/config"
	"github.com/example/liveshift/internal/store"
)

type demoState struct {
	Phase         string
	TrafficPct    int
	PendingOutbox int
	Backfill      map[string]int
	Divergences   int
	LastGate      string
	GatePassed    bool
	StartTime     time.Time
	ElapsedTime   time.Duration
}

type phaseResult struct {
	Phase  string
	Passed bool
	Reason string
}

func main() {
	observation := flag.Duration("observation", 2*time.Second, "observation window per cutover step (default 2s for demo, 72h in prod)")
	cutoverSteps := flag.String("cutover-steps", "1,10,50,100", "comma-separated cutover percentages")
	keep := flag.Bool("keep", false, "do not stop docker compose after demo")
	seedSize := flag.Int("seed-size", 100, "number of test records")
	flag.Parse()

	var steps []int
	for _, s := range strings.Split(*cutoverSteps, ",") {
		v, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || v < 0 || v > 100 {
			continue
		}
		steps = append(steps, v)
	}

	// Check prerequisites
	if err := checkPrerequisites(); err != nil {
		log.Fatalf("prerequisite check failed: %v", err)
	}

	// Load config
	cfg := config.MustLoadConfig()

	// Docker compose up (must run before the first DB connection)
	log.Println("bringing up docker compose...")
	if err := runCmd("docker", "compose", "-f", "deploy/docker-compose.yml", "up", "-d"); err != nil {
		log.Fatalf("docker compose up failed: %v", err)
	}

	// Wait for database to accept connections
	log.Println("waiting for database healthchecks...")
	if err := waitForDatabase(cfg.DatabaseURL(), 60*time.Second); err != nil {
		log.Fatalf("database not ready: %v", err)
	}

	// Initialize store
	s, err := store.NewStore(cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("failed to create store: %v", err)
	}
	defer s.Close()

	ctx := context.Background()

	// Signal handling
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Println("signal received, cleaning up...")
		os.Exit(0)
	}()

	// Start demo state
	state := &demoState{
		Phase:     "preflight",
		Backfill:  make(map[string]int),
		StartTime: time.Now(),
	}

	// Start live view in background
	done := make(chan struct{})
	go liveView(state, done)

	results := runPhases(ctx, s, state, *seedSize, steps, *observation)

	close(done)
	time.Sleep(1100 * time.Millisecond)
	state.ElapsedTime = time.Since(state.StartTime)

	printSummary(results, state)

	if !*keep {
		log.Println("Stopping docker compose...")
		if err := runCmd("docker", "compose", "-f", "deploy/docker-compose.yml", "down"); err != nil {
			log.Printf("docker compose down failed: %v", err)
		}
	}

	for _, r := range results {
		if !r.Passed {
			os.Exit(1)
		}
	}
}

func runPhases(ctx context.Context, s *store.Store, state *demoState, seedSize int, steps []int, observation time.Duration) []phaseResult {
	var results []phaseResult

	pass := func(phase, reason string) {
		state.LastGate = "passed"
		state.GatePassed = true
		results = append(results, phaseResult{Phase: phase, Passed: true, Reason: reason})
	}
	fail := func(phase, reason string) []phaseResult {
		state.LastGate = "failed"
		state.GatePassed = false
		results = append(results, phaseResult{Phase: phase, Passed: false, Reason: reason})
		return results
	}

	// Docker compose is already up and the DB is ready; go straight to preflight.

	// Fase 0: preflight -> gate
	state.Phase = "0-preflight"
	log.Println("Fase 0: preflight gate")
	if err := s.Migrate(ctx); err != nil {
		log.Printf("failed to migrate schema: %v", err)
		return fail("0-preflight", "schema migration failed")
	}
	if err := s.ResetTestData(ctx); err != nil {
		log.Printf("failed to reset demo data: %v", err)
		return fail("0-preflight", "data reset failed")
	}
	pass("0-preflight", "schema OK, data reset")

	// Seed real data through cmd/seed
	state.Phase = "seed"
	log.Printf("seeding %d test records...", seedSize)
	if err := runGo([]string{fmt.Sprintf("SEED_AMOUNT=%d", seedSize)}, "./cmd/seed", "--amount", strconv.Itoa(seedSize)); err != nil {
		log.Printf("seed failed: %v", err)
		return fail("seed", "seed binary failed")
	}

	// Fase 1: dual-write -> drain outbox -> gate
	state.Phase = "1-dual-write"
	log.Println("Fase 1: dual-write gate (drain outbox)")
	if err := runGo(nil, "./cmd/worker", "--batch", "100"); err != nil {
		log.Printf("worker failed: %v", err)
		return fail("1-dual-write", "worker binary failed")
	}
	pending, err := s.CountPendingOutbox(ctx)
	if err != nil {
		log.Printf("count pending outbox failed: %v", err)
		return fail("1-dual-write", "could not count pending outbox")
	}
	state.PendingOutbox = pending
	if pending != 0 {
		return fail("1-dual-write", fmt.Sprintf("outbox pending=%d", pending))
	}
	pass("1-dual-write", "outbox pending=0")

	// Fase 2: backfill -> gate
	state.Phase = "2-backfill"
	log.Println("Fase 2: backfill")
	if err := runGo(nil, "./cmd/backfill", "--batch", "100", "--log-format", "text"); err != nil {
		log.Printf("backfill failed: %v", err)
		return fail("2-backfill", "backfill binary failed")
	}
	state.Backfill["tables"] = 100
	pass("2-backfill", "backfill finished")

	// Fase 3: reconcile -> 0 divergences -> gate
	state.Phase = "3-reconcile"
	log.Println("Fase 3: reconcile")
	out, err := runGoCapture(nil, "./cmd/reconcile", "--batch", "100", "--log-format", "json")
	if err != nil {
		log.Printf("reconcile failed: %v", err)
		return fail("3-reconcile", "reconcile binary failed")
	}
	missing, extra, ok := parseReconcileSummary(out)
	if !ok {
		return fail("3-reconcile", "could not read reconcile summary")
	}
	state.Divergences = missing + extra
	if state.Divergences != 0 {
		return fail("3-reconcile", fmt.Sprintf("%d divergences (missing=%d extra=%d)", state.Divergences, missing, extra))
	}
	pass("3-reconcile", "0 divergences")

	// Fase 4: cutover gradual con steps
	state.Phase = "4-cutover"
	log.Println("Fase 4: gradual cutover")
	for _, step := range steps {
		state.TrafficPct = step
		phase := fmt.Sprintf("4-cutover-%d%%", step)
		log.Printf("Cutover step: %d%% traffic to v2", step)
		if err := runGo(nil, "./cmd/traffic", "--pct", strconv.Itoa(step), "--log-format", "text"); err != nil {
			_ = runGo(nil, "./cmd/traffic", "--pct", "0", "--log-format", "text")
			state.TrafficPct = 0
			return fail(phase, "traffic binary failed; rolled back to 0%")
		}
		time.Sleep(observation)
		pct, err := s.GetTrafficPercentage(ctx)
		if err != nil || pct != step {
			_ = runGo(nil, "./cmd/traffic", "--pct", "0", "--log-format", "text")
			state.TrafficPct = 0
			return fail(phase, fmt.Sprintf("traffic gate failed; rolled back to 0%% (got %d%%)", pct))
		}
		pass(phase, fmt.Sprintf("traffic at %d%%", step))
	}

	// Estado final: TERMINADO
	state.Phase = "TERMINADO"
	log.Println("Demo completado - all phases passed")
	return results
}

func parseReconcileSummary(out string) (missing, extra int, ok bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var rec struct {
			Msg          string `json:"msg"`
			TotalMissing int    `json:"total_missing"`
			TotalExtra   int    `json:"total_extra"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec.Msg == "reconcile done" {
			return rec.TotalMissing, rec.TotalExtra, true
		}
	}
	return 0, 0, false
}

func waitForDatabase(dsn string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		s, err := store.NewStore(dsn)
		if err == nil {
			s.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func checkPrerequisites() error {
	// Check docker
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("docker not found in PATH")
	}
	// Check docker compose
	cmd := exec.Command("docker", "compose", "version")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker compose not available")
	}
	return nil
}

func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// runGo runs a Go package with `go run`, streaming its output to the terminal.
func runGo(extraEnv []string, args ...string) error {
	_, err := runGoCapture(extraEnv, args...)
	return err
}

// runGoCapture runs a Go package with `go run`, streams its output and also
// returns a copy of stdout so callers can parse structured log lines.
func runGoCapture(extraEnv []string, args ...string) (string, error) {
	cmd := exec.Command("go", append([]string{"run"}, args...)...)
	var buf bytes.Buffer
	cmd.Stdout = io.MultiWriter(os.Stdout, &buf)
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), extraEnv...)
	err := cmd.Run()
	return buf.String(), err
}

func liveView(state *demoState, done chan struct{}) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	clearScreen := "\033[2J\033[H"

	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			// Update elapsed time
			state.ElapsedTime = time.Since(state.StartTime)

			// Clear screen and print
			fmt.Print(clearScreen)
			fmt.Println("=== LiveShift Demo - Live View ===")
			fmt.Printf("Phase: %s | Elapsed: %s\n\n", state.Phase, state.ElapsedTime.Round(time.Second))

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "Metric\tValue")
			fmt.Fprintln(w, "------\t-----")
			fmt.Fprintf(w, "Traffic %% to v2\t%d%%\n", state.TrafficPct)
			fmt.Fprintf(w, "Pending outbox\t%d\n", state.PendingOutbox)
			fmt.Fprintf(w, "Divergences\t%d\n", state.Divergences)
			fmt.Fprintf(w, "Last gate\t%s\n", state.LastGate)
			fmt.Fprintln(w)
			fmt.Fprintln(w, "Backfill progress:")
			for table, pct := range state.Backfill {
				fmt.Fprintf(w, "  %s\t%d%%\n", table, pct)
			}
			w.Flush()
		}
	}
}

func printSummary(results []phaseResult, state *demoState) {
	fmt.Println("\n=== Demo Summary ===")
	fmt.Printf("Total elapsed: %s\n", state.ElapsedTime.Round(time.Second))
	fmt.Println("\nPhase results:")
	for _, r := range results {
		status := "PASS"
		if !r.Passed {
			status = "FAIL"
		}
		fmt.Printf("  [%s] %s: %s\n", status, r.Phase, r.Reason)
	}
	passed := 0
	for _, r := range results {
		if r.Passed {
			passed++
		}
	}
	fmt.Printf("\nPassed: %d/%d phases\n", passed, len(results))
	if passed == len(results) {
		fmt.Println("Status: TERMINADO ✓")
	} else {
		fmt.Println("Status: INCOMPLETE (some gates failed)")
	}
}
