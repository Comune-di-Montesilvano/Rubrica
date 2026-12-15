package remota

import (
	"os"
	"testing"
)

// PBKDF2 a 600.000 iterazioni per ogni login renderebbe la suite lentissima (con -race):
// nei test bastano poche iterazioni, l'algoritmo e' lo stesso.
func TestMain(m *testing.M) {
	pbkdf2Iter = 1000
	os.Exit(m.Run())
}
