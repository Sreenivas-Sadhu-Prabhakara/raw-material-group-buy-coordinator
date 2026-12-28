// Package groupbuy is the whole of the tool's logic: a group-buy with the
// supplier's price tiers, members' pledges, the threshold, the per-member cost
// split, the tax-invoice note for each member and the pickup lists. It does no
// input or output; the server wraps it.
package groupbuy

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Market decides the currency, the tax words and the identifier check.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// ParseMarket accepts IN or PH and nothing else.
func ParseMarket(s string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(s))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	}
	return "", fmt.Errorf("market %q is not IN (India) or PH (Philippines)", s)
}

func (m Market) Symbol() string {
	if m == Philippines {
		return "₱"
	}
	return "₹"
}

func (m Market) TaxName() string {
	if m == Philippines {
		return "VAT"
	}
	return "GST"
}

func (m Market) TaxIDName() string {
	if m == Philippines {
		return "TIN"
	}
	return "GSTIN"
}

// Status of a buy. Pledges and the quote can change only while it is open.
type Status string

const (
	Open      Status = "open"
	Ordered   Status = "ordered"
	Closed    Status = "closed"
	Cancelled Status = "cancelled"
)

// Tier is one line of the supplier's quote: from MinQty upwards, every unit
// costs UnitPrice (all-units pricing). Prices are before tax.
type Tier struct {
	MinQty    Milli `json:"minQty"`
	UnitPrice Minor `json:"unitPrice"`
}

// Split says how a shared cost is divided.
const (
	ByQty   = "qty"
	ByEqual = "equal"
)

// Cost is a shared cost such as freight or a loading charge, as paid.
type Cost struct {
	Label  string `json:"label"`
	Amount Minor  `json:"amount"`
	Split  string `json:"split"`
}

// Quote is the part of a buy that is frozen once the order is placed, so a
// price cannot be changed afterwards to make the shares read differently.
type Quote struct {
	Tiers       []Tier `json:"tiers"`
	RetailPrice Minor  `json:"retailPrice"` // per unit before tax; 0 means not entered
	TaxRateBP   *int64 `json:"taxRateBP"`   // the operator's figure; nil means not entered
}

// OrderSnap records what the order was placed at.
type OrderSnap struct {
	TierIndex int   `json:"tierIndex"`
	MinQty    Milli `json:"minQty"`
	UnitPrice Minor `json:"unitPrice"`
	TotalQty  Milli `json:"totalQty"`
}

// Invoice holds the supplier's actual figures, added up across its invoices
// for this buy if it billed members separately.
type Invoice struct {
	Ref       string `json:"ref"`
	Qty       Milli  `json:"qty"`
	Goods     Minor  `json:"goods"`
	Tax       Minor  `json:"tax"`
	EnteredAt string `json:"enteredAt"`
}

// Pledge is one member's promised quantity.
type Pledge struct {
	ID          string `json:"id"`
	Member      string `json:"member"`
	Contact     string `json:"contact"`
	Registered  bool   `json:"registered"` // GST- or VAT-registered, as the member says
	TaxID       string `json:"taxId"`
	OwnInvoice  bool   `json:"ownInvoice"` // asks the supplier for an invoice in their own name
	Qty         Milli  `json:"qty"`
	Pickup      string `json:"pickup"`
	Withdrawn   bool   `json:"withdrawn"`
	PledgedAt   string `json:"pledgedAt"`
	ChangedAt   string `json:"changedAt"`
	Received    *Milli `json:"received"` // nil: not recorded, counted at the pledged quantity
	CollectedAt string `json:"collectedAt"`
}

// Buy is one group-buy.
type Buy struct {
	ID                    string     `json:"id"`
	Market                Market     `json:"market"`
	Material              string     `json:"material"`
	Unit                  string     `json:"unit"`
	Supplier              string     `json:"supplier"`
	Coordinator           string     `json:"coordinator"`
	CoordinatorRegistered bool       `json:"coordinatorRegistered"`
	CoordinatorTaxID      string     `json:"coordinatorTaxId"`
	PledgeBy              string     `json:"pledgeBy"`
	Pickups               []string   `json:"pickups"`
	Quote                 Quote      `json:"quote"`
	Costs                 []Cost     `json:"costs"`
	Status                Status     `json:"status"`
	CreatedAt             string     `json:"createdAt"`
	OrderedAt             string     `json:"orderedAt"`
	Ordered               *OrderSnap `json:"ordered"`
	Invoice               *Invoice   `json:"invoice"`
	ClosedAt              string     `json:"closedAt"`
	Pledges               []Pledge   `json:"pledges"`
}

// Register is everything the data file holds.
type Register struct {
	Version int   `json:"version"`
	NextID  int   `json:"nextId"`
	Buys    []Buy `json:"buys"`
}

// New is an empty register.
func New() *Register { return &Register{Version: 1, Buys: []Buy{}} }

// Normalise fills nil slices so the JSON and the interface see empty lists.
func (r *Register) Normalise() {
	if r.Buys == nil {
		r.Buys = []Buy{}
	}
	for i := range r.Buys {
		b := &r.Buys[i]
		if b.Pickups == nil {
			b.Pickups = []string{}
		}
		if b.Costs == nil {
			b.Costs = []Cost{}
		}
		if b.Pledges == nil {
			b.Pledges = []Pledge{}
		}
		if b.Quote.Tiers == nil {
			b.Quote.Tiers = []Tier{}
		}
	}
}

func (r *Register) newID(prefix string) string {
	r.NextID++
	return fmt.Sprintf("%s%d", prefix, r.NextID)
}

func stamp(now time.Time) string { return now.Format(time.RFC3339) }

// Find returns the buy with that id.
func (r *Register) Find(id string) (*Buy, error) {
	for i := range r.Buys {
		if r.Buys[i].ID == id {
			return &r.Buys[i], nil
		}
	}
	return nil, fmt.Errorf("no group-buy %q", id)
}

func (b *Buy) pledge(id string) (*Pledge, error) {
	for i := range b.Pledges {
		if b.Pledges[i].ID == id {
			return &b.Pledges[i], nil
		}
	}
	return nil, fmt.Errorf("no pledge %q on this buy", id)
}

// ---------- the buy and its quote ----------

// TierInput and the other inputs carry numbers as the user typed them, so the
// one strict parser in money.go reads every one of them.
type TierInput struct {
	MinQty    string `json:"minQty"`
	UnitPrice string `json:"unitPrice"`
}

type BuyInput struct {
	ID                    string      `json:"id"`
	Market                string      `json:"market"`
	Material              string      `json:"material"`
	Unit                  string      `json:"unit"`
	Supplier              string      `json:"supplier"`
	Coordinator           string      `json:"coordinator"`
	CoordinatorRegistered bool        `json:"coordinatorRegistered"`
	CoordinatorTaxID      string      `json:"coordinatorTaxId"`
	PledgeBy              string      `json:"pledgeBy"`
	Pickups               []string    `json:"pickups"`
	Tiers                 []TierInput `json:"tiers"`
	RetailPrice           string      `json:"retailPrice"`
	TaxRate               string      `json:"taxRate"`
}

// PutBuy opens a new buy (empty ID) or changes an open one.
func (r *Register) PutBuy(in BuyInput, now time.Time) (Buy, error) {
	market, err := ParseMarket(in.Market)
	if err != nil {
		return Buy{}, err
	}
	b := Buy{
		Market:                market,
		Material:              strings.TrimSpace(in.Material),
		Unit:                  strings.TrimSpace(in.Unit),
		Supplier:              strings.TrimSpace(in.Supplier),
		Coordinator:           strings.TrimSpace(in.Coordinator),
		CoordinatorRegistered: in.CoordinatorRegistered,
		CoordinatorTaxID:      strings.ToUpper(strings.TrimSpace(in.CoordinatorTaxID)),
		PledgeBy:              strings.TrimSpace(in.PledgeBy),
	}
	if b.Material == "" || b.Unit == "" || b.Coordinator == "" {
		return Buy{}, fmt.Errorf("a group-buy needs the material, the unit it is sold in and the coordinator's name")
	}
	if b.PledgeBy != "" {
		if _, err := time.Parse("2006-01-02", b.PledgeBy); err != nil {
			return Buy{}, fmt.Errorf("pledge-by date %q is not a date", b.PledgeBy)
		}
	}
	if err := CheckTaxID(market, b.CoordinatorTaxID); err != nil {
		return Buy{}, fmt.Errorf("coordinator: %v", err)
	}
	seen := map[string]bool{}
	b.Pickups = []string{}
	for _, p := range in.Pickups {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if seen[NormaliseName(p)] {
			return Buy{}, fmt.Errorf("pickup point %q is listed twice (case, spaces and punctuation ignored)", p)
		}
		seen[NormaliseName(p)] = true
		b.Pickups = append(b.Pickups, p)
	}
	if b.Quote, err = parseQuote(in); err != nil {
		return Buy{}, err
	}

	if in.ID == "" {
		b.ID = r.newID("gb")
		b.Status = Open
		b.CreatedAt = stamp(now)
		b.Costs = []Cost{}
		b.Pledges = []Pledge{}
		r.Buys = append(r.Buys, b)
		return b, nil
	}
	old, err := r.Find(in.ID)
	if err != nil {
		return Buy{}, err
	}
	if old.Status != Open {
		return Buy{}, fmt.Errorf("this buy is %s: its quote and details were frozen when the order was placed", old.Status)
	}
	if len(old.Pledges) > 0 {
		if old.Market != b.Market {
			return Buy{}, fmt.Errorf("the market cannot change once members have pledged: their amounts are in %s", old.Market.Symbol())
		}
		if old.Unit != b.Unit {
			return Buy{}, fmt.Errorf("the unit cannot change once members have pledged: their quantities were pledged in %s", old.Unit)
		}
		for _, p := range old.Pledges {
			if !p.Withdrawn && p.Pickup != "" && !seen[NormaliseName(p.Pickup)] {
				return Buy{}, fmt.Errorf("pickup point %q is still chosen by %s: move that pledge first", p.Pickup, p.Member)
			}
		}
	}
	b.ID, b.Status, b.CreatedAt, b.Costs, b.Pledges = old.ID, old.Status, old.CreatedAt, old.Costs, old.Pledges
	*old = b
	return b, nil
}

func parseQuote(in BuyInput) (Quote, error) {
	q := Quote{Tiers: []Tier{}}
	for i, t := range in.Tiers {
		if strings.TrimSpace(t.MinQty) == "" && strings.TrimSpace(t.UnitPrice) == "" {
			continue
		}
		min, err := ParseQty(t.MinQty)
		if err != nil {
			return q, fmt.Errorf("price tier %d: %v", i+1, err)
		}
		price, err := ParseMoney(t.UnitPrice)
		if err != nil {
			return q, fmt.Errorf("price tier %d: %v", i+1, err)
		}
		if min <= 0 || price <= 0 {
			return q, fmt.Errorf("price tier %d needs a quantity and a price above zero", i+1)
		}
		q.Tiers = append(q.Tiers, Tier{MinQty: min, UnitPrice: price})
	}
	if len(q.Tiers) == 0 {
		return q, fmt.Errorf("enter at least one wholesale price tier from the supplier's quote: from what quantity, at what price per unit")
	}
	sort.Slice(q.Tiers, func(i, j int) bool { return q.Tiers[i].MinQty < q.Tiers[j].MinQty })
	for i := 1; i < len(q.Tiers); i++ {
		if q.Tiers[i].MinQty == q.Tiers[i-1].MinQty {
			return q, fmt.Errorf("two price tiers start at %s", FormatQty(q.Tiers[i].MinQty))
		}
	}
	if s := strings.TrimSpace(in.RetailPrice); s != "" {
		p, err := ParseMoney(s)
		if err != nil {
			return q, fmt.Errorf("retail price: %v", err)
		}
		q.RetailPrice = p
	}
	if s := strings.TrimSpace(in.TaxRate); s != "" {
		bp, err := ParseRate(s)
		if err != nil {
			return q, fmt.Errorf("tax rate: %v", err)
		}
		q.TaxRateBP = &bp
	}
	return q, nil
}

// CostInput is a shared cost as typed.
type CostInput struct {
	Label  string `json:"label"`
	Amount string `json:"amount"`
	Split  string `json:"split"`
}

// SetCosts replaces the shared costs. They can change after ordering, because
// the freight bill usually arrives after the goods; not once the buy is closed.
func (r *Register) SetCosts(id string, in []CostInput) error {
	b, err := r.Find(id)
	if err != nil {
		return err
	}
	if b.Status != Open && b.Status != Ordered {
		return fmt.Errorf("this buy is %s: its shared costs can no longer change", b.Status)
	}
	costs := []Cost{}
	for i, c := range in {
		label := strings.TrimSpace(c.Label)
		if label == "" && strings.TrimSpace(c.Amount) == "" {
			continue
		}
		amount, err := ParseMoney(c.Amount)
		if err != nil {
			return fmt.Errorf("shared cost %d: %v", i+1, err)
		}
		if label == "" {
			return fmt.Errorf("shared cost %d needs a label such as freight", i+1)
		}
		if c.Split != ByQty && c.Split != ByEqual {
			return fmt.Errorf("shared cost %q: split %q is not by quantity or equally", label, c.Split)
		}
		costs = append(costs, Cost{Label: label, Amount: amount, Split: c.Split})
	}
	b.Costs = costs
	return nil
}

// ---------- pledges ----------

type PledgeInput struct {
	BuyID      string `json:"buyId"`
	ID         string `json:"id"`
	Member     string `json:"member"`
	Contact    string `json:"contact"`
	Registered bool   `json:"registered"`
	TaxID      string `json:"taxId"`
	OwnInvoice bool   `json:"ownInvoice"`
	Qty        string `json:"qty"`
	Pickup     string `json:"pickup"`
}

// PutPledge adds a pledge (empty ID) or changes one, while the buy is open.
func (r *Register) PutPledge(in PledgeInput, now time.Time) (Pledge, error) {
	b, err := r.Find(in.BuyID)
	if err != nil {
		return Pledge{}, err
	}
	if b.Status != Open {
		return Pledge{}, fmt.Errorf("this buy is %s: pledges were frozen when the order was placed", b.Status)
	}
	if b.PledgeBy != "" && now.Format("2006-01-02") > b.PledgeBy {
		return Pledge{}, fmt.Errorf("pledging closed on %s; change the pledge-by date on the buy if you are still taking pledges", b.PledgeBy)
	}
	p := Pledge{
		Member:     strings.Join(strings.Fields(in.Member), " "),
		Contact:    strings.TrimSpace(in.Contact),
		Registered: in.Registered,
		TaxID:      strings.ToUpper(strings.TrimSpace(in.TaxID)),
		OwnInvoice: in.OwnInvoice,
	}
	if NormaliseName(p.Member) == "" {
		return Pledge{}, fmt.Errorf("a pledge needs the member's name")
	}
	if p.Qty, err = ParseQty(in.Qty); err != nil {
		return Pledge{}, err
	}
	if p.Qty <= 0 {
		return Pledge{}, fmt.Errorf("a pledge needs a quantity above zero")
	}
	if err := CheckTaxID(b.Market, p.TaxID); err != nil {
		return Pledge{}, fmt.Errorf("%s: %v", p.Member, err)
	}
	if p.TaxID != "" && !p.Registered && b.Market == India {
		return Pledge{}, fmt.Errorf("%s has a GSTIN but is marked not registered: tick registered, or clear the GSTIN", p.Member)
	}
	if p.OwnInvoice && (!p.Registered || p.TaxID == "") {
		return Pledge{}, fmt.Errorf("%s: an invoice in the member's own name is only asked for when the member is %s-registered and the %s is recorded", p.Member, b.Market.TaxName(), b.Market.TaxIDName())
	}
	pickup := strings.TrimSpace(in.Pickup)
	if len(b.Pickups) > 0 {
		match := ""
		for _, point := range b.Pickups {
			if NormaliseName(point) == NormaliseName(pickup) {
				match = point
			}
		}
		if match == "" {
			return Pledge{}, fmt.Errorf("choose one of this buy's pickup points for %s", p.Member)
		}
		p.Pickup = match
	} else if pickup != "" {
		return Pledge{}, fmt.Errorf("this buy has no pickup points yet; add them to the buy first")
	}

	key := NormaliseName(p.Member)
	for _, other := range b.Pledges {
		if other.ID != in.ID && NormaliseName(other.Member) == key {
			hint := "change that pledge instead"
			if other.Withdrawn {
				hint = "it is withdrawn: restore it and change it instead"
			}
			return Pledge{}, fmt.Errorf("%q already has a pledge as %q (case, spaces and punctuation ignored); %s", p.Member, other.Member, hint)
		}
	}

	if in.ID == "" {
		p.ID = r.newID("p")
		p.PledgedAt = stamp(now)
		b.Pledges = append(b.Pledges, p)
		return p, nil
	}
	old, err := b.pledge(in.ID)
	if err != nil {
		return Pledge{}, err
	}
	if old.Withdrawn {
		return Pledge{}, fmt.Errorf("%s's pledge is withdrawn: restore it before changing it", old.Member)
	}
	p.ID, p.PledgedAt, p.ChangedAt = old.ID, old.PledgedAt, stamp(now)
	*old = p
	return p, nil
}

// Withdraw takes a pledge out of the total, or puts it back. It stays on the
// list, marked, so the history of who dropped out is visible.
func (r *Register) Withdraw(buyID, pledgeID string, withdrawn bool, now time.Time) error {
	b, err := r.Find(buyID)
	if err != nil {
		return err
	}
	if b.Status != Open {
		return fmt.Errorf("this buy is %s: pledges were frozen when the order was placed; record what the member actually took under delivery instead", b.Status)
	}
	p, err := b.pledge(pledgeID)
	if err != nil {
		return err
	}
	p.Withdrawn, p.ChangedAt = withdrawn, stamp(now)
	return nil
}

// Active is the pledges that count.
func (b *Buy) Active() []Pledge {
	out := []Pledge{}
	for _, p := range b.Pledges {
		if !p.Withdrawn {
			out = append(out, p)
		}
	}
	return out
}

// PledgedTotal adds up the active pledges.
func (b *Buy) PledgedTotal() Milli {
	var t Milli
	for _, p := range b.Active() {
		t += p.Qty
	}
	return t
}

// TierFor is the highest tier the quantity reaches, or -1.
func (q Quote) TierFor(total Milli) int {
	at := -1
	for i, t := range q.Tiers {
		if total >= t.MinQty {
			at = i
		}
	}
	return at
}

// ---------- order, delivery, close ----------

// PlaceOrder freezes the quote and the pledges at the tier the total reaches.
func (r *Register) PlaceOrder(id string, now time.Time) error {
	b, err := r.Find(id)
	if err != nil {
		return err
	}
	if b.Status != Open {
		return fmt.Errorf("this buy is already %s", b.Status)
	}
	total := b.PledgedTotal()
	at := b.Quote.TierFor(total)
	if at < 0 {
		low := b.Quote.Tiers[0].MinQty
		return fmt.Errorf("%s %s pledged is below the supplier's lowest wholesale quantity of %s %s: short by %s %s, so no quoted price applies",
			FormatQty(total), b.Unit, FormatQty(low), b.Unit, FormatQty(low-total), b.Unit)
	}
	t := b.Quote.Tiers[at]
	b.Ordered = &OrderSnap{TierIndex: at, MinQty: t.MinQty, UnitPrice: t.UnitPrice, TotalQty: total}
	b.Status, b.OrderedAt = Ordered, stamp(now)
	return nil
}

type DeliveryInput struct {
	BuyID    string            `json:"buyId"`
	Ref      string            `json:"ref"`
	Qty      string            `json:"qty"`
	Goods    string            `json:"goods"`
	Tax      string            `json:"tax"`
	Received map[string]string `json:"received"` // pledge id → quantity; empty means not recorded
}

// RecordDelivery enters the supplier's invoice totals and what each member
// actually received. Both can be corrected until the buy is closed.
func (r *Register) RecordDelivery(in DeliveryInput, now time.Time) error {
	b, err := r.Find(in.BuyID)
	if err != nil {
		return err
	}
	if b.Status != Ordered {
		return fmt.Errorf("the invoice is entered after the order is placed and before the buy is closed; this buy is %s", b.Status)
	}
	inv := Invoice{Ref: strings.TrimSpace(in.Ref), EnteredAt: stamp(now)}
	if inv.Qty, err = ParseQty(in.Qty); err != nil {
		return fmt.Errorf("invoiced quantity: %v", err)
	}
	if inv.Goods, err = ParseMoney(in.Goods); err != nil {
		return fmt.Errorf("goods value on the invoice: %v", err)
	}
	if inv.Tax, err = ParseMoney(in.Tax); err != nil {
		return fmt.Errorf("%s on the invoice (type 0 if none): %v", b.Market.TaxName(), err)
	}
	if inv.Qty <= 0 || inv.Goods <= 0 {
		return fmt.Errorf("the invoice needs a quantity and a goods value above zero")
	}
	received := map[string]*Milli{}
	for pid, raw := range in.Received {
		p, err := b.pledge(pid)
		if err != nil {
			return err
		}
		if p.Withdrawn {
			return fmt.Errorf("%s withdrew before the order", p.Member)
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		q, err := ParseQty(raw)
		if err != nil {
			return fmt.Errorf("%s received: %v", p.Member, err)
		}
		received[pid] = &q
	}
	for i := range b.Pledges {
		b.Pledges[i].Received = received[b.Pledges[i].ID]
	}
	b.Invoice = &inv
	return nil
}

// SetCollected marks a member's goods as handed over, or clears the mark.
func (r *Register) SetCollected(buyID, pledgeID string, collected bool, now time.Time) error {
	b, err := r.Find(buyID)
	if err != nil {
		return err
	}
	if b.Status != Ordered && b.Status != Closed {
		return fmt.Errorf("goods are handed over after the order is placed; this buy is %s", b.Status)
	}
	p, err := b.pledge(pledgeID)
	if err != nil {
		return err
	}
	if p.Withdrawn {
		return fmt.Errorf("%s withdrew before the order", p.Member)
	}
	p.CollectedAt = ""
	if collected {
		p.CollectedAt = stamp(now)
	}
	return nil
}

// CloseBuy makes the shares final. It needs the invoice.
func (r *Register) CloseBuy(id string, now time.Time) error {
	b, err := r.Find(id)
	if err != nil {
		return err
	}
	if b.Status != Ordered || b.Invoice == nil {
		return fmt.Errorf("a buy is closed after its order is placed and the supplier's invoice is entered")
	}
	b.Status, b.ClosedAt = Closed, stamp(now)
	return nil
}

// CancelBuy abandons a buy that has no invoice yet.
func (r *Register) CancelBuy(id string, now time.Time) error {
	b, err := r.Find(id)
	if err != nil {
		return err
	}
	if b.Status == Closed || b.Status == Cancelled || b.Invoice != nil {
		return fmt.Errorf("only a buy without an invoice can be cancelled")
	}
	b.Status, b.ClosedAt = Cancelled, stamp(now)
	return nil
}
