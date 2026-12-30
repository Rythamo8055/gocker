package calm

import (
	"context"
	"testing"
	"time"
)

func TestFaultStaysWhereItIs(t *testing.T) {
	told := make(chan string, 1)
	f := func(what string) { told <- what }
	Tell.Store(&f)
	defer Tell.Store(nil)
	gave := false
	err := Do("work", func() {
		defer func() { gave = true }()
		var m map[string]int
		m["x"] = 1
	})
	if err == nil || !gave || <-told != "work" {
		t.Fatal(err, gave)
	}
	if err := Do("work", func() {}); err != nil {
		t.Fatal(err)
	}
}

func TestKeepBeginsAgain(t *testing.T) {
	first = time.Millisecond
	n := 0
	Keep(t.Context(), "loop", func(context.Context) {
		if n++; n < 4 {
			panic("again")
		}
	})
	if n != 4 {
		t.Fatal(n)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	Keep(ctx, "loop", func(context.Context) { panic("for ever") })
}
