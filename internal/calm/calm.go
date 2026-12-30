// Package calm keeps one fault in the program from ending all of it. Gocker is also what stands before every site, so a
// panic in some background work would close them all. Work that is behind Do only loses itself.
package calm

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Tell is called when a part had a fault, not more than once in ten minutes for the same part.
var Tell atomic.Pointer[func(what string)]

// Do runs fn and returns an error when it panics. What fn holds has to be given back with defer.
func Do(what string, fn func()) (err error) {
	defer func() {
		v := recover()
		if v == nil {
			return
		}
		err = fmt.Errorf("panic: %v", v)
		mu.Lock()
		quiet := time.Since(last[what]) < most
		if !quiet {
			last[what] = time.Now()
		}
		mu.Unlock()
		if quiet { // what is done every few seconds would fill the log
			return
		}
		slog.Error("a fault in Gocker, the rest goes on", "part", what, "err", v, "stack", string(debug.Stack()))
		if f := Tell.Load(); f != nil {
			go (*f)(what)
		}
	}()
	fn()
	return nil
}

var (
	first, most = time.Second, 10 * time.Minute

	mu   sync.Mutex
	last = map[string]time.Time{}
)

// Keep runs fn, which works until ctx ends, and begins it again after a panic, later each time.
func Keep(ctx context.Context, what string, fn func(context.Context)) {
	for wait := first; ; wait = min(2*wait, most) {
		began := time.Now()
		if Do(what, func() { fn(ctx) }) == nil {
			return
		}
		if time.Since(began) > most { // it went well for a while
			wait = first
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
