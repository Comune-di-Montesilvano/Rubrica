package remota

import (
	"fmt"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) add(d time.Duration)     { c.t = c.t.Add(d) }
func newFakeClock() *fakeClock               { return &fakeClock{t: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)} }
func failN(l *Limiter, ip string, n int)     { for i := 0; i < n; i++ { l.Fail(ip) } }

func TestLimiterBlocksAfterTen(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	failN(l, "1.1.1.1", 9)
	if d := l.Blocked("1.1.1.1"); d != 0 {
		t.Fatalf("bloccato dopo 9: %v", d)
	}
	l.Fail("1.1.1.1")
	if d := l.Blocked("1.1.1.1"); d != 15*time.Minute {
		t.Fatalf("dopo 10: %v", d)
	}
	if d := l.Blocked("2.2.2.2"); d != 0 {
		t.Fatalf("altro IP bloccato: %v", d)
	}
	c.add(15 * time.Minute)
	if d := l.Blocked("1.1.1.1"); d != 0 {
		t.Fatalf("ancora bloccato: %v", d)
	}
}

func TestLimiterEscalates(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	for _, want := range []time.Duration{15 * time.Minute, time.Hour, 24 * time.Hour, 24 * time.Hour} {
		failN(l, "1.1.1.1", 10)
		if d := l.Blocked("1.1.1.1"); d != want {
			t.Fatalf("atteso %v, ottenuto %v", want, d)
		}
		c.add(want)
	}
}

func TestLimiterWindow(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	failN(l, "1.1.1.1", 9)
	c.add(16 * time.Minute)
	l.Fail("1.1.1.1")
	if d := l.Blocked("1.1.1.1"); d != 0 {
		t.Fatalf("bloccato con falliti fuori finestra: %v", d)
	}
}

func TestLimiterSuccessResets(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	failN(l, "1.1.1.1", 10)
	c.add(15 * time.Minute)
	l.Success("1.1.1.1")
	failN(l, "1.1.1.1", 10)
	if d := l.Blocked("1.1.1.1"); d != 15*time.Minute {
		t.Fatalf("dopo successo atteso 15m, ottenuto %v", d)
	}
}

func TestLimiterDecay(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	failN(l, "1.1.1.1", 10)
	c.add(24*time.Hour + 16*time.Minute) // 24h dalla fine del blocco
	failN(l, "1.1.1.1", 10)
	if d := l.Blocked("1.1.1.1"); d != 15*time.Minute {
		t.Fatalf("dopo 24h atteso 15m, ottenuto %v", d)
	}
}

func TestLimiterGlobalSlowdown(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	for i := 0; i < 30; i++ {
		if d := l.Fail(fmt.Sprintf("10.0.0.%d", i)); d != time.Second {
			t.Fatalf("fallito %d: ritardo %v", i+1, d)
		}
	}
	if d := l.Fail("10.0.1.1"); d != 6*time.Second {
		t.Fatalf("31° fallito: ritardo %v", d)
	}
	c.add(61 * time.Minute)
	if d := l.Fail("10.0.1.2"); d != time.Second {
		t.Fatalf("dopo un'ora: ritardo %v", d)
	}
}

func TestLimiterCleanup(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	failN(l, "1.1.1.1", 3)
	failN(l, "2.2.2.2", 10)
	c.add(25 * time.Hour)
	l.Cleanup()
	l.mu.Lock()
	n, g := len(l.ips), len(l.global)
	l.mu.Unlock()
	if n != 0 || g != 0 {
		t.Fatalf("dopo cleanup: %d IP, %d globali", n, g)
	}
}

func TestLimiterCleanupKeepsActiveBlock(t *testing.T) {
	c := newFakeClock()
	l := NewLimiter(c.now)
	for i := 0; i < 3; i++ { // porta l'IP al blocco di 24h
		failN(l, "1.1.1.1", 10)
		if i < 2 {
			c.add(l.Blocked("1.1.1.1"))
		}
	}
	c.add(23 * time.Hour)
	l.Cleanup()
	if d := l.Blocked("1.1.1.1"); d != time.Hour {
		t.Fatalf("blocco perso dal cleanup: %v", d)
	}
}
