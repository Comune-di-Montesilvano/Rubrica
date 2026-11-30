package remota

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestClientCerca(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/cerca" || q.Get("q") != "rossi" || q.Get("limite") != "25" || q.Get("gruppi") != "1" || q.Get("brevi") != "1" {
			t.Errorf("richiesta inattesa: %s", r.URL)
		}
		w.Write([]byte(`{"gruppi":[{"nome":"Ufficio Tributi","numero":"600"}],"contatti":[{"uid":"mrossi","nome":"Mario Rossi","reparto":"Tributi","interno":"700, 701","mail":"m@x.it","breve":"0700"}],"altri":[{"nome":"BIBLIOTECA CENTRALE","breve":"7151"}]}`))
	}))
	defer srv.Close()

	got, err := NewClient(srv.URL).Cerca(context.Background(), "rossi")
	if err != nil {
		t.Fatal(err)
	}
	want := Risultati{
		Uffici:  []Ufficio{{Nome: "Ufficio Tributi", Numero: "600"}},
		Persone: []Persona{{Nome: "Mario Rossi", Reparto: "Tributi", Interno: "700, 701", Mail: "m@x.it", Breve: "0700"}},
		Altri:   []Altro{{Nome: "BIBLIOTECA CENTRALE", Breve: "7151"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}

func TestClientCercaEncoding(t *testing.T) {
	const q = "d'annunzio nicolò & c"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("q"); got != q {
			t.Errorf("q ricevuta %q", got)
		}
		w.Write([]byte(`{"gruppi":[],"contatti":[]}`))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL).Cerca(context.Background(), q); err != nil {
		t.Fatal(err)
	}
}

func TestClientCercaErrore500(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`{"errore":"ricerca non riuscita"}`))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL).Cerca(context.Background(), "ro"); err == nil {
		t.Fatal("atteso errore su 500")
	}
}

func TestClientCercaServerGiu(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	if _, err := NewClient(url).Cerca(context.Background(), "ro"); err == nil {
		t.Fatal("atteso errore con server spento")
	}
}

func TestClientCercaTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := NewClient(srv.URL).Cerca(ctx, "ro"); err == nil {
		t.Fatal("atteso errore per timeout")
	}
}

func TestClientTimeoutDefault(t *testing.T) {
	if d := NewClient("http://x").http.Timeout; d != 5*time.Second {
		t.Fatalf("timeout %v", d)
	}
}

func TestClientErroreSenzaQuery(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	_, err := NewClient(url).Cerca(context.Background(), "cognomesegreto")
	if err == nil || strings.Contains(err.Error(), "cognomesegreto") {
		t.Fatalf("la query compare nell'errore (finirebbe nei log): %v", err)
	}
}
