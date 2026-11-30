package remota

import (
	"sync"
	"time"
)

// Soglie della protezione brute force (vedi design, sezione Login).
const (
	failThreshold   = 10               // falliti nella finestra che fanno scattare il blocco
	failWindow      = 15 * time.Minute // finestra mobile dei falliti per IP
	historyReset    = 24 * time.Hour   // senza errori né blocchi per tanto, l'IP riparte da zero
	globalWindow    = time.Hour
	globalThreshold = 30 // oltre questi falliti globali nell'ultima ora scatta il freno
	failDelay       = time.Second
	globalDelay     = 5 * time.Second
)

// blockSteps: durata del blocco al 1°, 2°, 3°+ blocco dello stesso IP.
var blockSteps = []time.Duration{15 * time.Minute, time.Hour, 24 * time.Hour}

type ipState struct {
	fails        []time.Time // falliti dentro failWindow
	level        int         // blocchi già subiti
	lastFail     time.Time
	blockedUntil time.Time
}

// Limiter: protezione brute force del login, in memoria (si azzera al
// riavvio). Blocco per IP progressivo + rallentamento globale, mai blocco
// globale: un attaccante non deve poter chiudere fuori il centralinista.
type Limiter struct {
	now    func() time.Time
	mu     sync.Mutex
	ips    map[string]*ipState
	global []time.Time // falliti di tutti gli IP dentro globalWindow
}

func NewLimiter(now func() time.Time) *Limiter {
	return &Limiter{now: now, ips: map[string]*ipState{}}
}

// stale: l'IP non sbaglia e non è bloccato da più di historyReset.
func (st *ipState) stale(now time.Time) bool {
	last := st.lastFail
	if st.blockedUntil.After(last) {
		last = st.blockedUntil
	}
	return now.Sub(last) > historyReset
}

// Blocked: tempo residuo di blocco dell'IP, 0 se libero.
func (l *Limiter) Blocked(ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.ips[ip]
	if st == nil {
		return 0
	}
	if d := st.blockedUntil.Sub(l.now()); d > 0 {
		return d
	}
	return 0
}

// Fail registra un login fallito e ritorna il ritardo da applicare prima
// della risposta.
func (l *Limiter) Fail(ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	st := l.ips[ip]
	if st == nil || st.stale(now) {
		st = &ipState{}
		l.ips[ip] = st
	}
	st.fails = append(prune(st.fails, now, failWindow), now)
	st.lastFail = now
	if len(st.fails) >= failThreshold {
		st.blockedUntil = now.Add(blockSteps[min(st.level, len(blockSteps)-1)])
		st.level++
		st.fails = nil
	}

	l.global = append(prune(l.global, now, globalWindow), now)
	if len(l.global) > globalThreshold {
		return failDelay + globalDelay
	}
	return failDelay
}

// Success azzera lo storico dell'IP.
func (l *Limiter) Success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.ips, ip)
}

// Cleanup rimuove gli IP senza blocco attivo né errori recenti e i
// falliti globali fuori finestra (evita crescita senza limite).
func (l *Limiter) Cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for ip, st := range l.ips {
		if st.stale(now) {
			delete(l.ips, ip)
		}
	}
	l.global = prune(l.global, now, globalWindow)
}

// prune tiene solo i tempi più recenti di window.
func prune(ts []time.Time, now time.Time, window time.Duration) []time.Time {
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= window {
		i++
	}
	return ts[i:]
}
