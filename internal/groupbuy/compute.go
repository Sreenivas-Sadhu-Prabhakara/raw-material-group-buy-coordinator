package groupbuy

import (
	"fmt"
	"strings"
)

// Stage says where the figures come from.
const (
	StageNone     = "none"     // no quoted price applies yet: nothing to split
	StageEstimate = "estimate" // from the quoted tier
	StageInvoice  = "invoice"  // from the supplier's invoice
	StageFinal    = "final"    // from the invoice, buy closed
)

// Threshold is the answer to "have we reached the wholesale quantity?".
type Threshold struct {
	Total     Milli    `json:"total"`
	TotalText string   `json:"totalText"`
	Members   int      `json:"members"`
	Reached   bool     `json:"reached"`
	Headline  string   `json:"headline"`
	Next      string   `json:"next"`
	Fragile   []string `json:"fragile"` // pledges whose withdrawal alone drops below the tier
	Rule      string   `json:"rule"`
}

// ShareRow is one member's share, with every part shown.
type ShareRow struct {
	PledgeID   string   `json:"pledgeId"`
	Member     string   `json:"member"`
	Qty        Milli    `json:"qty"`
	QtyText    string   `json:"qtyText"`
	QtyNote    string   `json:"qtyNote"`
	Goods      Minor    `json:"goods"`
	Tax        Minor    `json:"tax"`
	Costs      []Minor  `json:"costs"`
	Total      Minor    `json:"total"`
	GoodsText  string   `json:"goodsText"`
	TaxText    string   `json:"taxText"`
	CostTexts  []string `json:"costTexts"`
	TotalText  string   `json:"totalText"`
	Retail     string   `json:"retail"` // the comparison, in words
	DearerThan bool     `json:"dearerThanRetail"`
	Pickup     string   `json:"pickup"`
	Collected  string   `json:"collected"`
}

// CreditNote is what the tax on a member's share means for them.
type CreditNote struct {
	Who        string `json:"who"`
	Verdict    string `json:"verdict"`
	Rule       string `json:"rule"`
	Unverified bool   `json:"unverified"`
}

// InvoiceLine is one line of the request the coordinator sends the supplier.
type InvoiceLine struct {
	BillTo    string `json:"billTo"`
	TaxID     string `json:"taxId"`
	Qty       Milli  `json:"qty"`
	QtyText   string `json:"qtyText"`
	PriceText string `json:"priceText"`
	GoodsText string `json:"goodsText"`
	TaxText   string `json:"taxText"`
	Members   string `json:"members"`
}

// PickupGroup is who collects what at one pickup point.
type PickupGroup struct {
	Point string     `json:"point"`
	Rows  []ShareRow `json:"rows"`
	Qty   string     `json:"qty"`
	Due   string     `json:"due"`
}

// View is everything the interface shows about one buy, worked out here so
// the browser never computes a share itself.
type View struct {
	Buy           Buy           `json:"buy"`
	Stage         string        `json:"stage"`
	Stamp         string        `json:"stamp"`
	Threshold     Threshold     `json:"threshold"`
	UnitPrice     string        `json:"unitPrice"`
	TaxRate       string        `json:"taxRate"`
	CostLabels    []string      `json:"costLabels"`
	Shares        []ShareRow    `json:"shares"`
	GoodsTotal    string        `json:"goodsTotal"`
	TaxTotal      string        `json:"taxTotal"`
	CostTotals    []string      `json:"costTotals"`
	GrandTotal    string        `json:"grandTotal"`
	SplitRule     string        `json:"splitRule"`
	Warnings      []string      `json:"warnings"`
	Credit        []CreditNote  `json:"credit"`
	InvoiceLines  []InvoiceLine `json:"invoiceLines"`
	InvoiceNote   string        `json:"invoiceNote"`
	Pickups       []PickupGroup `json:"pickups"`
	Uncollected   int           `json:"uncollected"`
	TiersText     []string      `json:"tiersText"`
	RetailText    string        `json:"retailText"`
	CanOrder      bool          `json:"canOrder"`
	CanClose      bool          `json:"canClose"`
	ReceivedTotal string        `json:"receivedTotal"`
}

// Compute builds the view of a buy.
func Compute(b Buy) View {
	m := b.Market
	v := View{Buy: b, Warnings: []string{}, Credit: []CreditNote{}, Shares: []ShareRow{},
		InvoiceLines: []InvoiceLine{}, Pickups: []PickupGroup{}, CostLabels: []string{}, CostTotals: []string{}, TiersText: []string{}}
	for _, t := range b.Quote.Tiers {
		v.TiersText = append(v.TiersText, fmt.Sprintf("from %s %s: %s per %s", FormatQty(t.MinQty), b.Unit, Format(m, t.UnitPrice), b.Unit))
	}
	for i := 1; i < len(b.Quote.Tiers); i++ {
		if b.Quote.Tiers[i].UnitPrice >= b.Quote.Tiers[i-1].UnitPrice {
			v.Warnings = append(v.Warnings, fmt.Sprintf("The %s %s tier is not cheaper than the tier below it: check the quote for a typing mistake.", FormatQty(b.Quote.Tiers[i].MinQty), b.Unit))
		}
	}
	if b.Quote.RetailPrice > 0 {
		v.RetailText = fmt.Sprintf("%s per %s", Format(m, b.Quote.RetailPrice), b.Unit)
	} else {
		v.RetailText = "not entered"
	}
	if b.Quote.TaxRateBP != nil {
		v.TaxRate = FormatRate(*b.Quote.TaxRateBP)
	}
	v.Threshold = threshold(b)
	v.Warnings = append(v.Warnings, lookalikes(b)...)

	// Which price, which quantities, which totals.
	active := b.Active()
	weights := make([]int64, len(active))
	var price Minor
	var goods, tax Minor
	switch {
	case b.Invoice != nil:
		v.Stage = StageInvoice
		if b.Status == Closed {
			v.Stage = StageFinal
		}
		price = b.Ordered.UnitPrice
		goods, tax = b.Invoice.Goods, b.Invoice.Tax
		var got Milli
		for i, p := range active {
			q := p.Qty
			if p.Received != nil {
				q = *p.Received
			}
			weights[i] = int64(q)
			got += q
		}
		v.ReceivedTotal = FormatQty(got)
		v.Warnings = append(v.Warnings, deliveryWarnings(b, got)...)
	case b.Ordered != nil:
		v.Stage = StageEstimate
		price = b.Ordered.UnitPrice
	default:
		at := b.Quote.TierFor(v.Threshold.Total)
		if at < 0 {
			v.Stage = StageNone
		} else {
			v.Stage = StageEstimate
			price = b.Quote.Tiers[at].UnitPrice
		}
	}
	if v.Stage == StageEstimate {
		var total Milli
		for i, p := range active {
			weights[i] = int64(p.Qty)
			total += p.Qty
		}
		goods = Times(total, price)
		if b.Quote.TaxRateBP != nil {
			tax = ApplyRate(goods, *b.Quote.TaxRateBP)
		}
	}
	if price > 0 {
		v.UnitPrice = fmt.Sprintf("%s per %s", Format(m, price), b.Unit)
	}
	v.Stamp = stampText(b, v.Stage)
	v.CanOrder = b.Status == Open && v.Stage == StageEstimate
	v.CanClose = b.Status == Ordered && b.Invoice != nil

	if v.Stage != StageNone {
		v.split(b, active, weights, goods, tax)
	}
	v.Credit = creditNotes(b)
	v.invoiceRequest(b, active, price)
	v.pickupGroups(b)
	return v
}

func threshold(b Buy) Threshold {
	m, u := b.Market, b.Unit
	t := Threshold{Total: b.PledgedTotal(), Members: len(b.Active()), Fragile: []string{},
		Rule: "Price tiers are the supplier's quote as you typed it, applied to every unit of the order (all-units): the whole order is priced at the highest tier the total reaches. Withdrawn pledges do not count."}
	t.TotalText = FormatQty(t.Total) + " " + u
	if b.Ordered != nil {
		t.Reached = true
		t.Headline = fmt.Sprintf("Ordered at the %s %s tier, %s per %s, for %s %s pledged by %d members.",
			FormatQty(b.Ordered.MinQty), u, Format(m, b.Ordered.UnitPrice), u, FormatQty(b.Ordered.TotalQty), u, t.Members)
		return t
	}
	if len(b.Quote.Tiers) == 0 {
		t.Headline = "No price tiers entered."
		return t
	}
	at := b.Quote.TierFor(t.Total)
	if at < 0 {
		low := b.Quote.Tiers[0]
		t.Headline = fmt.Sprintf("Not reached: %s pledged by %d members. The supplier's lowest wholesale quantity is %s %s, so %s %s more is needed before any quoted price applies.",
			t.TotalText, t.Members, FormatQty(low.MinQty), u, FormatQty(low.MinQty-t.Total), u)
		return t
	}
	tier := b.Quote.Tiers[at]
	t.Reached = true
	t.Headline = fmt.Sprintf("Reached: %s pledged by %d members reaches the %s %s tier at %s per %s.",
		t.TotalText, t.Members, FormatQty(tier.MinQty), u, Format(m, tier.UnitPrice), u)
	if at+1 < len(b.Quote.Tiers) {
		next := b.Quote.Tiers[at+1]
		t.Next = fmt.Sprintf("The next tier, %s per %s, starts at %s %s: %s %s more.",
			Format(m, next.UnitPrice), u, FormatQty(next.MinQty), u, FormatQty(next.MinQty-t.Total), u)
		// All-units cliff: the larger order can cost less in total than the one pledged.
		if now, up := Times(t.Total, tier.UnitPrice), Times(next.MinQty, next.UnitPrice); up <= now {
			word := "less than"
			if up == now {
				word = "the same as"
			}
			t.Next += fmt.Sprintf(" Ordering %s %s at that tier would cost %s before tax, %s the %s that the %s pledged costs now.",
				FormatQty(next.MinQty), u, Format(m, up), word, Format(m, now), t.TotalText)
		}
	}
	for _, p := range b.Active() {
		if t.Total-p.Qty < tier.MinQty {
			t.Fragile = append(t.Fragile, fmt.Sprintf("%s (%s %s)", p.Member, FormatQty(p.Qty), u))
		}
	}
	return t
}

// lookalikes names pledges that give the same contact: probably one member
// typed two ways, counted twice in the total.
func lookalikes(b Buy) []string {
	out := []string{}
	seen := map[string]string{}
	for _, p := range b.Active() {
		key := NormaliseName(p.Contact)
		if key == "" {
			continue
		}
		if first, ok := seen[key]; ok {
			out = append(out, fmt.Sprintf("%s and %s give the same contact. If they are one member typed two ways, the total counts them twice: withdraw one.", first, p.Member))
			continue
		}
		seen[key] = p.Member
	}
	active := b.Active()
	for i, a := range active {
		for _, o := range active[i+1:] {
			sameContact := NormaliseName(a.Contact) != "" && NormaliseName(a.Contact) == NormaliseName(o.Contact)
			if !sameContact && namesAlike(a.Member, o.Member) {
				out = append(out, fmt.Sprintf("%s and %s may be one member typed two ways (an initial, or a name with and without the surname). If so, the total counts them twice: withdraw one.", a.Member, o.Member))
			}
		}
	}
	return out
}

// namesAlike catches the look-alikes NormaliseName cannot: "A. Rao" and
// "Asha Rao" (same last word, one first word an initial of the other), and
// "Asha" and "Asha Rao" (one name is the other's first word alone).
func namesAlike(a, b string) bool {
	split := func(s string) [][]rune {
		var out [][]rune
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127)
		}) {
			out = append(out, []rune(w))
		}
		return out
	}
	wa, wb := split(a), split(b)
	if len(wa) == 0 || len(wb) == 0 {
		return false
	}
	if len(wa) == 1 || len(wb) == 1 {
		return len(wa) != len(wb) && string(wa[0]) == string(wb[0])
	}
	if string(wa[len(wa)-1]) != string(wb[len(wb)-1]) {
		return false
	}
	fa, fb := wa[0], wb[0]
	return string(fa) == string(fb) || ((len(fa) == 1 || len(fb) == 1) && fa[0] == fb[0])
}

func deliveryWarnings(b Buy, got Milli) []string {
	m, u, inv := b.Market, b.Unit, b.Invoice
	out := []string{}
	if inv.Qty != b.Ordered.TotalQty {
		out = append(out, fmt.Sprintf("The invoice is for %s %s; the order was for %s %s.", FormatQty(inv.Qty), u, FormatQty(b.Ordered.TotalQty), u))
	}
	if want := Times(inv.Qty, b.Ordered.UnitPrice); want != inv.Goods {
		diff := inv.Goods - want
		word := "more"
		if diff < 0 {
			diff, word = -diff, "less"
		}
		out = append(out, fmt.Sprintf("The invoice's goods value %s is %s %s than %s %s at the ordered price of %s (%s). Check the invoice against the quote before closing.",
			Format(m, inv.Goods), Format(m, diff), word, FormatQty(inv.Qty), u, Format(m, b.Ordered.UnitPrice), Format(m, want)))
	}
	switch {
	case got < inv.Qty:
		short := inv.Qty - got
		out = append(out, fmt.Sprintf("Members are recorded as receiving %s %s, %s %s less than invoiced. The cost of that %s %s (about %s at the ordered price) is being spread over every member by quantity received. If it was short-delivered or damaged, claim it from the supplier; if someone took it, record it against them.",
			FormatQty(got), u, FormatQty(short), u, FormatQty(short), u, Format(m, Times(short, b.Ordered.UnitPrice))))
	case got > inv.Qty:
		out = append(out, fmt.Sprintf("Members are recorded as receiving %s %s, more than the %s %s invoiced. Check the received quantities.", FormatQty(got), u, FormatQty(inv.Qty), u))
	}
	for _, p := range b.Active() {
		if p.Received == nil {
			out = append(out, fmt.Sprintf("%s's received quantity is not recorded: counted at the pledged %s %s.", p.Member, FormatQty(p.Qty), u))
		}
	}
	return out
}

func stampText(b Buy, stage string) string {
	tax := ""
	switch {
	case b.Quote.TaxRateBP == nil:
		tax = " Tax is not entered, so these shares leave it out."
	default:
		tax = fmt.Sprintf(" %s at %s is your own figure, not looked up by this tool: check current rules for this material.", b.Market.TaxName(), FormatRate(*b.Quote.TaxRateBP))
	}
	switch stage {
	case StageNone:
		return "No shares yet: the pledged total has not reached any quoted price tier."
	case StageEstimate:
		return "ESTIMATE from the supplier's quoted tier, not from an invoice." + tax + " Shares are recalculated from the invoice once it is entered."
	case StageInvoice:
		return "From the supplier's invoice as entered. Not final until the buy is closed."
	}
	return "FINAL: from the supplier's invoice, buy closed on " + strings.SplitN(b.ClosedAt, "T", 2)[0] + "."
}

func (v *View) split(b Buy, active []Pledge, weights []int64, goods, tax Minor) {
	m, u := b.Market, b.Unit
	goodsParts := Allocate(goods, weights)
	taxParts := Allocate(tax, weights)
	costParts := make([][]Minor, len(b.Costs))
	some := false
	for _, w := range weights {
		some = some || w > 0
	}
	if !some && (goods > 0 || tax > 0) {
		v.Warnings = append(v.Warnings, "No member is recorded as receiving anything, so nothing can be split.")
	}
	var costSum Minor
	for c, cost := range b.Costs {
		w := weights
		if cost.Split == ByEqual {
			w = make([]int64, len(weights))
			for i := range weights {
				if weights[i] > 0 {
					w[i] = 1
				}
			}
		}
		costParts[c] = Allocate(cost.Amount, w)
		v.CostLabels = append(v.CostLabels, cost.Label)
		v.CostTotals = append(v.CostTotals, Format(m, cost.Amount))
		costSum += cost.Amount
	}
	for i, p := range active {
		q := Milli(weights[i])
		row := ShareRow{PledgeID: p.ID, Member: p.Member, Qty: q, QtyText: FormatQty(q) + " " + u,
			Goods: goodsParts[i], Tax: taxParts[i], Costs: []Minor{}, CostTexts: []string{}, Pickup: p.Pickup}
		if v.Stage != StageEstimate && p.Received == nil {
			row.QtyNote = "pledged; received not recorded"
		} else if v.Stage != StageEstimate && q != p.Qty {
			row.QtyNote = "pledged " + FormatQty(p.Qty)
		}
		if p.CollectedAt != "" {
			row.Collected = strings.SplitN(p.CollectedAt, "T", 2)[0]
		}
		row.Total = row.Goods + row.Tax
		var mine Minor
		for c := range b.Costs {
			part := costParts[c][i]
			row.Costs = append(row.Costs, part)
			row.CostTexts = append(row.CostTexts, Format(m, part))
			mine += part
		}
		row.Total += mine
		row.GoodsText, row.TaxText, row.TotalText = Format(m, row.Goods), Format(m, row.Tax), Format(m, row.Total)
		if b.Quote.TaxRateBP == nil && v.Stage == StageEstimate {
			row.TaxText = "not entered"
		}
		row.Retail, row.DearerThan = retail(b, q, row.Goods+mine)
		if q > 0 && row.Total == 0 {
			v.Warnings = append(v.Warnings, fmt.Sprintf("%s's share rounds to %s: the quantity is too small to carry a whole %s of cost.", p.Member, Format(m, 0), map[Market]string{India: "paisa", Philippines: "centavo"}[m]))
		}
		if row.DearerThan {
			v.Warnings = append(v.Warnings, fmt.Sprintf("%s pays more through this group-buy than at the retail price: %s.", p.Member, row.Retail))
		}
		v.Shares = append(v.Shares, row)
	}
	v.GoodsTotal, v.TaxTotal = Format(m, goods), Format(m, tax)
	v.GrandTotal = Format(m, goods+tax+costSum)
	v.SplitRule = "Goods and tax are split by quantity; each shared cost by quantity or equally among the members taking goods, as set. " +
		"Each part is rounded down to the " + map[Market]string{India: "paisa", Philippines: "centavo"}[m] +
		" and the few left over go one each to the largest remainders (ties to the earlier pledge), so every column adds up exactly to its total."
}

// retail compares a member's goods and shared costs, before tax, with buying
// the same quantity at the retail price before tax.
func retail(b Buy, q Milli, mine Minor) (string, bool) {
	m := b.Market
	if b.Quote.RetailPrice == 0 {
		return "no retail price entered, so no saving is worked out", false
	}
	shop := Times(q, b.Quote.RetailPrice)
	switch {
	case mine < shop:
		return fmt.Sprintf("saves %s against %s at retail (before tax)", Format(m, shop-mine), Format(m, shop)), false
	case mine > shop:
		return fmt.Sprintf("costs %s more than %s at retail (before tax)", Format(m, mine-shop), Format(m, shop)), true
	}
	return "costs the same as retail (before tax)", false
}

// ---------- tax invoices ----------

const (
	ruleIN = "CGST Act 2017 s.16(1) and s.16(2)(a): credit is taken by the registered person the supply is made to, who holds the tax invoice; CGST Rules 2017 rule 46: a tax invoice carries the recipient's name, address and GSTIN when the recipient is registered."
	rulePH = "NIRC s.110(A) and s.113 as amended by RA 11976 (Ease of Paying Taxes Act): input VAT is supported by a VAT invoice, which shows the purchaser's name and TIN; since RA 11976 the official receipt is not the document for claiming input VAT."
)

func creditNotes(b Buy) []CreditNote {
	out := []CreditNote{}
	tn, idn := b.Market.TaxName(), b.Market.TaxIDName()
	rule := ruleIN
	claim := "input tax credit"
	if b.Market == Philippines {
		rule, claim = rulePH, "input VAT"
	}
	pooled := fmt.Sprintf("the pooled invoice made out to %s", b.Coordinator)
	for _, p := range b.Active() {
		n := CreditNote{Who: p.Member, Rule: rule}
		switch {
		case p.OwnInvoice:
			n.Verdict = fmt.Sprintf("Can be claimed by %s only on the supplier's invoice made out to %s %s for %s's quantity, and only if the other conditions of the law are met (goods received, the supplier reports and pays the tax). Ask the supplier for it before billing: see the invoice request.", p.Member, idn, p.TaxID, p.Member)
		case p.Registered && p.TaxID == "":
			n.Verdict = fmt.Sprintf("%s is %s-registered but no %s is recorded, so the invoice request bills them inside %s. Record the %s and ask for an invoice in the member's own name to be able to claim %s.", p.Member, tn, idn, pooled, idn, claim)
		case p.Registered:
			n.Verdict = fmt.Sprintf("Not claimable as things stand: the %s is on %s, not on an invoice in %s's name. It is a cost to %s unless the supplier issues a separate invoice to %s %s.", tn, pooled, p.Member, p.Member, idn, p.TaxID)
		default:
			n.Verdict = fmt.Sprintf("%s is not %s-registered: the %s in the share is part of the cost and is not claimed back.", p.Member, tn, tn)
		}
		out = append(out, n)
	}
	c := CreditNote{Who: b.Coordinator + " (coordinator)", Rule: rule, Unverified: true}
	if b.CoordinatorRegistered && b.CoordinatorTaxID != "" {
		c.Verdict = fmt.Sprintf("The pooled invoice is in %s's %s, so the %s on the pooled part is %s's to claim, not the members' — while the members pay it in their shares. If %s takes that credit, passing the goods on to members for money may itself be a taxable supply by %s. This tool does not decide that: ask a tax adviser before claiming.", b.Coordinator, idn, tn, b.Coordinator, b.Coordinator, b.Coordinator)
	} else {
		c.Verdict = fmt.Sprintf("%s is not recorded as %s-registered, so nobody claims the %s on the pooled part: it is a cost shared by the members on it.", b.Coordinator, tn, tn)
	}
	return append(out, c)
}

func (v *View) invoiceRequest(b Buy, active []Pledge, price Minor) {
	m, u := b.Market, b.Unit
	v.InvoiceNote = "This is this tool's own working layout for asking the supplier how to bill, not a prescribed form. The supplier's own invoice must meet the invoicing rules; check it before you rely on it."
	if price == 0 {
		v.InvoiceNote = "No quoted price applies yet, so there is nothing to ask the supplier for. " + v.InvoiceNote
		return
	}
	line := func(billTo, id string, q Milli, members string) InvoiceLine {
		g := Times(q, price)
		l := InvoiceLine{BillTo: billTo, TaxID: id, Qty: q, QtyText: FormatQty(q) + " " + u, PriceText: Format(m, price),
			GoodsText: Format(m, g), TaxText: "rate not entered", Members: members}
		if b.Quote.TaxRateBP != nil {
			l.TaxText = Format(m, ApplyRate(g, *b.Quote.TaxRateBP)) + " at " + FormatRate(*b.Quote.TaxRateBP) + " (your figure)"
		}
		return l
	}
	var rest Milli
	names := []string{}
	for _, p := range active {
		if p.OwnInvoice {
			v.InvoiceLines = append(v.InvoiceLines, line(p.Member, p.TaxID, p.Qty, p.Member))
			continue
		}
		rest += p.Qty
		names = append(names, p.Member)
	}
	if rest > 0 {
		id := ""
		if b.CoordinatorRegistered {
			id = b.CoordinatorTaxID
		}
		v.InvoiceLines = append(v.InvoiceLines, line(b.Coordinator+" (pooled)", id, rest, strings.Join(names, ", ")))
	}
	if len(v.InvoiceLines) > 1 {
		v.InvoiceNote += " Separate invoices are each rounded on their own, so together they can differ by a few " +
			map[Market]string{India: "paise", Philippines: "centavos"}[m] + " from one invoice for the whole quantity."
	}
}

func (v *View) pickupGroups(b Buy) {
	groups := map[string]*PickupGroup{}
	order := []string{}
	for _, row := range v.Shares {
		point := row.Pickup
		if point == "" {
			point = "No pickup point chosen"
		}
		g, ok := groups[point]
		if !ok {
			g = &PickupGroup{Point: point, Rows: []ShareRow{}}
			groups[point] = g
			order = append(order, point)
		}
		g.Rows = append(g.Rows, row)
		if row.Collected == "" {
			v.Uncollected++
		}
	}
	for _, point := range order {
		g := groups[point]
		var q Milli
		var due Minor
		for _, r := range g.Rows {
			q += r.Qty
			due += r.Total
		}
		g.Qty, g.Due = FormatQty(q)+" "+b.Unit, Format(b.Market, due)
		v.Pickups = append(v.Pickups, *g)
	}
}
