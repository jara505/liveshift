package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"sync"
	"time"
)


func main() {
	rps := flag.Int("rps", 10, "requests per second")
	flag.Parse()

	log.Printf("LiveShift load generator starting at %d RPS with SEED=42", *rps)
	log.Println("press Ctrl+C to stop")

	// Set up signal handler
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGINT)

	var wg sync.WaitGroup
	done := make(chan struct{})

	// Producers: generate operations at the configured rate
	go func() {
		ticker := time.NewTicker(time.Second / time.Duration(*rps))
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				// Generate a synthetic operation
				select {
				case <-done:
					return
				default:
				}
			case <-stop:
				return
			}
		}
	}()

	// Wait for signal
	<-stop
	log.Println("receiving stop signal, shutting down...")
	close(done)
	wg.Wait()
	log.Println("load generator stopped")
}