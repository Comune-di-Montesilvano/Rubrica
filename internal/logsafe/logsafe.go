// Package logsafe neutralizza i valori controllati dall'utente prima di scriverli nei log:
// senza a capo, una richiesta non puo' falsificare righe di log (log injection).
package logsafe

import "strings"

// S restituisce s senza ritorni a capo (\r, \n): gli a capo diventano spazi.
func S(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.ReplaceAll(s, "\n", " ")
}

// E e' S applicata al testo di un errore (che puo' contenere input dell'utente); nil → "<nil>".
func E(err error) string {
	if err == nil {
		return "<nil>"
	}
	return S(err.Error())
}
