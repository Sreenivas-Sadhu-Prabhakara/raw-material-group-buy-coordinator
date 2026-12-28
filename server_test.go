package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/raw-material-group-buy-coordinator/internal/groupbuy"
)

func testServer(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	return NewServer(store, ui, func() time.Time { return time.Date(2026, 12, 29, 9, 0, 0, 0, time.Local) })
}

func call(t *testing.T, s *Server, method, path, body string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func TestRoundTripSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s := testServer(t, path)
	code, v, raw := call(t, s, "POST", "/api/buy", `{"market":"IN","material":"Clay","unit":"kg","coordinator":"Ravi","tiers":[{"minQty":"200","unitPrice":"18"}],"pickups":["Kiln yard"]}`)
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	id := v["buy"].(map[string]any)["id"].(string)
	for _, body := range []string{
		`{"buyId":"` + id + `","member":"Asha","qty":"1,50","pickup":"Kiln yard"}`,
	} {
		if code, _, raw := call(t, s, "PUT", "/api/pledge", body); code != 400 || !strings.Contains(raw, `\"1,50\"`) {
			t.Fatalf("a misplaced comma was not refused by name: %d %s", code, raw)
		}
	}
	if code, _, raw := call(t, s, "PUT", "/api/pledge", `{"buyId":"`+id+`","member":"Asha","qty":"150","pickup":"kiln YARD"}`); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	call(t, s, "PUT", "/api/pledge", `{"buyId":"`+id+`","member":"Bala","qty":"50","pickup":"Kiln yard"}`)
	if code, _, raw := call(t, s, "POST", "/api/order", `{"buyId":"`+id+`"}`); code != 200 {
		t.Fatalf("order: %d %s", code, raw)
	}

	s2 := testServer(t, path) // restart
	code, v, raw = call(t, s2, "GET", "/api/buy?id="+id, "")
	if code != 200 || v["buy"].(map[string]any)["status"] != "ordered" || !strings.Contains(raw, "₹3,600.00") {
		t.Fatalf("after restart: %d %s", code, raw)
	}
	req := httptest.NewRequest("GET", "/api/shares.csv?id="+id, nil)
	rec := httptest.NewRecorder()
	s2.ServeHTTP(rec, req)
	if cd := rec.Header().Get("Content-Disposition"); strings.Contains(cd, "Asha") || !strings.Contains(cd, id) {
		t.Fatalf("export filename %q", cd)
	}
	if !strings.Contains(rec.Body.String(), "Asha,150 kg,"+`"₹2,700.00"`) {
		t.Fatalf("shares csv:\n%s", rec.Body.String())
	}
}

func TestWritesNeedJSONAndKnownFields(t *testing.T) {
	s := testServer(t, filepath.Join(t.TempDir(), "data.json"))
	req := httptest.NewRequest("POST", "/api/buy", strings.NewReader(`{"market":"IN"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("a text/plain post was accepted: %d", rec.Code)
	}
	if code, _, _ := call(t, s, "POST", "/api/buy", `{"market":"IN","sneaky":1}`); code != 400 {
		t.Fatal("an unknown field was accepted")
	}
	if code, _, raw := call(t, s, "POST", "/api/buy", `{"market":"XX","material":"a","unit":"kg","coordinator":"c","tiers":[{"minQty":"1","unitPrice":"1"}]}`); code != 400 || !strings.Contains(raw, "not IN") {
		t.Fatalf("unknown market: %s", raw)
	}
	if code, _, _ := call(t, s, "GET", "/api/buy?id=nope", ""); code != 404 {
		t.Fatal("a missing buy did not answer 404")
	}
	if code, _, raw := call(t, s, "GET", "/", ""); code != 200 || !strings.Contains(raw, "Group-buy") {
		t.Fatalf("the interface is not served: %d", code)
	}
}

func TestDamagedDataFileIsRefused(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "cut off": `{"version":1,"buys":[{"id":"gb1"`, "another file": `{}`} {
		path := filepath.Join(t.TempDir(), "data.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s data file opened as a new register", name)
		}
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	count := func() (n int) { s.Read(func(r *groupbuy.Register) { n = len(r.Buys) }); return }
	add := func(fail error) error {
		return s.Write(func(r *groupbuy.Register) error {
			r.Buys = append(r.Buys, groupbuy.Buy{ID: "x"})
			return fail
		})
	}
	if err := add(nil); err != nil {
		t.Fatal(err)
	}
	if err := add(errors.New("no")); err == nil || count() != 1 {
		t.Fatalf("a rejected change stayed in memory: %d", count())
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // the folder is now a file, so the save fails
		t.Fatal(err)
	}
	if err := add(nil); err == nil || count() != 1 {
		t.Fatalf("an unsaved change stayed in memory: %d", count())
	}
}

// A version-1 file holding what the interface would never have saved must be
// refused at start-up: a buy with no price tiers crashed Place the order, and
// a negative pledge or an unknown market would be split as if it were real.
func TestImpossibleBuyInDataFileIsRefused(t *testing.T) {
	buy := func(market, tiers, pledges string) string {
		return `{"version":1,"nextId":3,"buys":[{"id":"gb1","market":"` + market + `","material":"m","unit":"kg","coordinator":"c","status":"open","quote":{"tiers":` + tiers + `},"pledges":` + pledges + `}]}`
	}
	tier := `[{"minQty":1000,"unitPrice":100}]`
	for name, body := range map[string]string{
		"no tiers":        buy("IN", `[]`, `[]`),
		"unknown market":  buy("XX", tier, `[]`),
		"negative pledge": buy("IN", tier, `[{"id":"p2","member":"A","qty":-5000}]`),
		"zero price tier": buy("IN", `[{"minQty":1000,"unitPrice":0}]`, `[]`),
	} {
		path := filepath.Join(t.TempDir(), "data.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s: data file opened", name)
		}
	}
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte(buy("IN", tier, `[{"id":"p2","member":"A","qty":5000}]`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("a sound file was refused: %v", err)
	}
}
