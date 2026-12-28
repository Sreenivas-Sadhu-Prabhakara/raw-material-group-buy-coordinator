package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/raw-material-group-buy-coordinator/internal/groupbuy"
)

// maxBodyBytes caps every request body. The interface never sends much.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; there is no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock, so "today" is read at the
// moment of each request and tests can fix it.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/buy", s.handleBuy)
	s.mux.HandleFunc("GET /api/shares.csv", s.csv("shares", groupbuy.WriteShares))
	s.mux.HandleFunc("GET /api/invoice-request.csv", s.csv("invoice-request", groupbuy.WriteInvoiceRequest))
	s.mux.HandleFunc("GET /api/pickups.csv", s.csv("pickups", groupbuy.WritePickups))

	s.mux.HandleFunc("POST /api/buy", s.handlePutBuy)
	s.mux.HandleFunc("PUT /api/costs", s.handleCosts)
	s.mux.HandleFunc("PUT /api/pledge", s.handlePledge)
	s.mux.HandleFunc("POST /api/withdraw", s.handleWithdraw)
	s.mux.HandleFunc("POST /api/order", s.handleAction(func(r *groupbuy.Register, id string, now time.Time) error { return r.PlaceOrder(id, now) }))
	s.mux.HandleFunc("PUT /api/delivery", s.handleDelivery)
	s.mux.HandleFunc("POST /api/collected", s.handleCollected)
	s.mux.HandleFunc("POST /api/close", s.handleAction(func(r *groupbuy.Register, id string, now time.Time) error { return r.CloseBuy(id, now) }))
	s.mux.HandleFunc("POST /api/cancel", s.handleAction(func(r *groupbuy.Register, id string, now time.Time) error { return r.CancelBuy(id, now) }))
}

// ---------- reads ----------

type buySummary struct {
	ID       string          `json:"id"`
	Material string          `json:"material"`
	Supplier string          `json:"supplier"`
	Market   groupbuy.Market `json:"market"`
	Status   groupbuy.Status `json:"status"`
	Members  int             `json:"members"`
	Total    string          `json:"total"`
	Headline string          `json:"headline"`
}

type stateResponse struct {
	Today    string       `json:"today"`
	DataFile string       `json:"dataFile"`
	Buys     []buySummary `json:"buys"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: s.now().Format("2006-01-02"), DataFile: s.store.Path(), Buys: []buySummary{}}
	s.store.Read(func(reg *groupbuy.Register) {
		for _, b := range reg.Buys {
			v := groupbuy.Compute(b)
			out.Buys = append(out.Buys, buySummary{ID: b.ID, Material: b.Material, Supplier: b.Supplier, Market: b.Market,
				Status: b.Status, Members: v.Threshold.Members, Total: v.Threshold.TotalText, Headline: v.Threshold.Headline})
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) view(id string) (groupbuy.View, error) {
	var v groupbuy.View
	var err error
	s.store.Read(func(reg *groupbuy.Register) {
		var b *groupbuy.Buy
		if b, err = reg.Find(id); err == nil {
			v = groupbuy.Compute(*b)
		}
	})
	return v, err
}

func (s *Server) handleBuy(w http.ResponseWriter, r *http.Request) {
	v, err := s.view(r.URL.Query().Get("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) csv(name string, write func(io.Writer, groupbuy.View) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := s.view(r.URL.Query().Get("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		// The filename carries the buy's id only: never a member's name or tax number.
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="group-buy-%s-%s.csv"`, v.Buy.ID, name))
		_ = write(w, v) // an export changes nothing; a failed one is simply downloaded again
	}
}

// ---------- writes ----------

// change runs fn under the store's write lock and answers with the buy's view.
func (s *Server) change(w http.ResponseWriter, id func() string, fn func(reg *groupbuy.Register, now time.Time) error) {
	now := s.now()
	if err := s.store.Write(func(reg *groupbuy.Register) error { return fn(reg, now) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	v, err := s.view(id())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handlePutBuy(w http.ResponseWriter, r *http.Request) {
	var in groupbuy.BuyInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved groupbuy.Buy
	s.change(w, func() string { return saved.ID }, func(reg *groupbuy.Register, now time.Time) (err error) {
		saved, err = reg.PutBuy(in, now)
		return err
	})
}

type costsRequest struct {
	BuyID string               `json:"buyId"`
	Costs []groupbuy.CostInput `json:"costs"`
}

func (s *Server) handleCosts(w http.ResponseWriter, r *http.Request) {
	var in costsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, func() string { return in.BuyID }, func(reg *groupbuy.Register, _ time.Time) error { return reg.SetCosts(in.BuyID, in.Costs) })
}

func (s *Server) handlePledge(w http.ResponseWriter, r *http.Request) {
	var in groupbuy.PledgeInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, func() string { return in.BuyID }, func(reg *groupbuy.Register, now time.Time) error {
		_, err := reg.PutPledge(in, now)
		return err
	})
}

type flagRequest struct {
	BuyID    string `json:"buyId"`
	PledgeID string `json:"pledgeId"`
	On       bool   `json:"on"`
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	var in flagRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, func() string { return in.BuyID }, func(reg *groupbuy.Register, now time.Time) error {
		return reg.Withdraw(in.BuyID, in.PledgeID, in.On, now)
	})
}

func (s *Server) handleCollected(w http.ResponseWriter, r *http.Request) {
	var in flagRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, func() string { return in.BuyID }, func(reg *groupbuy.Register, now time.Time) error {
		return reg.SetCollected(in.BuyID, in.PledgeID, in.On, now)
	})
}

func (s *Server) handleDelivery(w http.ResponseWriter, r *http.Request) {
	var in groupbuy.DeliveryInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.change(w, func() string { return in.BuyID }, func(reg *groupbuy.Register, now time.Time) error { return reg.RecordDelivery(in, now) })
}

type idRequest struct {
	BuyID string `json:"buyId"`
}

func (s *Server) handleAction(act func(*groupbuy.Register, string, time.Time) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in idRequest
		if err := decodeBody(r, &in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		s.change(w, func() string { return in.BuyID }, func(reg *groupbuy.Register, now time.Time) error { return act(reg, in.BuyID, now) })
	}
}

// ---------- plumbing ----------

// decodeBody insists on a JSON content type, so a page in another tab cannot
// post a form at the loopback address without the browser asking first.
func decodeBody(r *http.Request, target any) error {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		return errors.New("send the request as application/json")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": strings.TrimSpace(err.Error())})
}
