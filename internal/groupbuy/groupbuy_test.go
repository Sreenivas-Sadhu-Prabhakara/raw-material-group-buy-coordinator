package groupbuy

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

var day = time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)

func mustBuy(t *testing.T, r *Register, in BuyInput) Buy {
	t.Helper()
	b, err := r.PutBuy(in, day)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func pledge(t *testing.T, r *Register, buy, member, qty string) Pledge {
	t.Helper()
	p, err := r.PutPledge(PledgeInput{BuyID: buy, Member: member, Qty: qty}, day)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func yarnInput() BuyInput {
	return BuyInput{Market: "IN", Material: "Cotton yarn 2/40s", Unit: "kg", Supplier: "Mill", Coordinator: "Lakshmi",
		Tiers:       []TierInput{{MinQty: "100", UnitPrice: "350"}, {MinQty: "50", UnitPrice: "380"}},
		RetailPrice: "450", TaxRate: "5"}
}

// yarn is the hand-worked example: 40 + 35 + 20.5 + 4.5 = 100 kg.
func yarn(t *testing.T) (*Register, string) {
	r := New()
	b := mustBuy(t, r, yarnInput())
	if err := r.SetCosts(b.ID, []CostInput{{Label: "Freight", Amount: "1,200", Split: ByQty}, {Label: "Handling", Amount: "300", Split: ByEqual}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range [][2]string{{"Asha", "40"}, {"Bimla", "35"}, {"Chitra", "20.5"}, {"Devi", "4.5"}} {
		pledge(t, r, b.ID, p[0], p[1])
	}
	return r, b.ID
}

func view(t *testing.T, r *Register, id string) View {
	t.Helper()
	b, err := r.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return Compute(*b)
}

func hasWarning(v View, part string) bool {
	for _, w := range v.Warnings {
		if strings.Contains(w, part) {
			return true
		}
	}
	return false
}

// Risk: a mistyped number inflates the pledged total (trap 25).
func TestNumbersAcceptOnlyWellFormedCommas(t *testing.T) {
	good := map[string]int64{"1,00,000": 100000000, "100,000": 100000000, "12,34,567.5": 1234567500, "1,234,567": 1234567000, "1.5": 1500, "1,000": 1000000, ".5": 500}
	for in, want := range good {
		got, err := ParseQty(in)
		if err != nil || int64(got) != want {
			t.Errorf("ParseQty(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1,000,00", "10,0000", ",100", "1.2345", "-3", "", "1.5,0", "abc"} {
		if _, err := ParseQty(in); err == nil {
			t.Errorf("ParseQty(%q) was accepted", in)
		} else if !strings.Contains(err.Error(), in) {
			t.Errorf("the error for %q does not say what was typed: %v", in, err)
		}
	}
	for in, want := range map[string]Minor{"₹1,25,000.50": 12500050, "Rs. 380": 38000, "PHP 1,250": 125000, "₱80.5": 8050, "P 99": 9900} {
		if got, err := ParseMoney(in); err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseMoney("80,50"); err == nil {
		t.Error("a decimal comma was read as thousands")
	}
	if _, err := ParseMoney("1.005"); err == nil {
		t.Error("three decimal places of money were rounded instead of refused")
	}
	if got := Format(India, 12345678); got != "₹1,23,456.78" {
		t.Errorf("Indian format %s", got)
	}
	if got := Format(Philippines, 12345678); got != "₱123,456.78" {
		t.Errorf("Philippine format %s", got)
	}
}

// Risk: the threshold reads as reached on pledges that should not count.
func TestThresholdCountsOnlyActiveDistinctPledges(t *testing.T) {
	r, id := yarn(t)
	if _, err := r.PutPledge(PledgeInput{BuyID: id, Member: "  ASHA. ", Qty: "10"}, day); err == nil || !strings.Contains(err.Error(), "already has a pledge") {
		t.Fatalf("the same member typed another way pledged twice: %v", err)
	}
	v := view(t, r, id)
	if !v.Threshold.Reached || v.Threshold.Total != 100000 || !strings.Contains(v.Threshold.Headline, "100 kg tier") {
		t.Fatalf("threshold %+v", v.Threshold)
	}
	// At exactly 100 kg every pledge is critical: any one withdrawal drops below the tier.
	if len(v.Threshold.Fragile) != 4 {
		t.Fatalf("fragile %v", v.Threshold.Fragile)
	}
	devi := r.Buys[0].Pledges[3]
	if err := r.Withdraw(id, devi.ID, true, day); err != nil {
		t.Fatal(err)
	}
	v = view(t, r, id)
	if v.Threshold.Total != 95500 || !strings.Contains(v.Threshold.Headline, "50 kg tier at ₹380.00") || !strings.Contains(v.Threshold.Next, "4.5 kg more") {
		t.Fatalf("after a withdrawal: %+v", v.Threshold)
	}
	if len(v.Shares) != 3 {
		t.Fatalf("a withdrawn pledge still has a share")
	}
	// Two names, one phone: probably one member.
	if _, err := r.PutPledge(PledgeInput{BuyID: id, Member: "Asha R", Contact: "98450 12345", Qty: "2"}, day); err != nil {
		t.Fatal(err)
	}
	p := r.Buys[0].Pledges[0]
	if _, err := r.PutPledge(PledgeInput{BuyID: id, ID: p.ID, Member: p.Member, Contact: "9845012345", Qty: "40"}, day); err != nil {
		t.Fatal(err)
	}
	if v = view(t, r, id); !hasWarning(v, "same contact") {
		t.Fatalf("no look-alike warning: %v", v.Warnings)
	}
	// Below the lowest tier: no price, no shares, and the order is refused with the gap.
	r2 := New()
	b := mustBuy(t, r2, yarnInput())
	pledge(t, r2, b.ID, "Asha", "12.5")
	v = view(t, r2, b.ID)
	if v.Threshold.Reached || v.Stage != StageNone || len(v.Shares) != 0 || !strings.Contains(v.Threshold.Headline, "37.5 kg more") {
		t.Fatalf("below threshold: %+v %s", v.Threshold, v.Stage)
	}
	if err := r2.PlaceOrder(b.ID, day); err == nil || !strings.Contains(err.Error(), "short by 37.5 kg") {
		t.Fatalf("ordered below the threshold: %v", err)
	}
}

// Risk: shares that do not add up to the bill. The worked example by hand.
func TestWorkedExampleMatchesHandCalculation(t *testing.T) {
	r, id := yarn(t)
	v := view(t, r, id)
	if v.Stage != StageEstimate || !strings.HasPrefix(v.Stamp, "ESTIMATE") || !strings.Contains(v.Stamp, "check current rules") {
		t.Fatalf("stage %s stamp %q", v.Stage, v.Stamp)
	}
	want := map[string][5]Minor{ // goods, tax, freight, handling, total — worked by hand
		"Asha":   {1400000, 70000, 48000, 7500, 1525500},
		"Bimla":  {1225000, 61250, 42000, 7500, 1335750},
		"Chitra": {717500, 35875, 24600, 7500, 785475},
		"Devi":   {157500, 7875, 5400, 7500, 178275},
	}
	var sum Minor
	for _, s := range v.Shares {
		w := want[s.Member]
		got := [5]Minor{s.Goods, s.Tax, s.Costs[0], s.Costs[1], s.Total}
		if got != w {
			t.Errorf("%s: got %v want %v", s.Member, got, w)
		}
		sum += s.Total
	}
	if sum != 3825000 || v.GrandTotal != "₹38,250.00" {
		t.Fatalf("shares add to %d, grand total %s", sum, v.GrandTotal)
	}
	if devi := v.Shares[3]; devi.Retail != "saves ₹321.00 against ₹2,025.00 at retail (before tax)" || devi.DearerThan {
		t.Fatalf("Devi retail: %q", devi.Retail)
	}
}

func TestAllocateAlwaysAddsUpExactly(t *testing.T) {
	if got := Allocate(100, []int64{1, 1, 1}); got[0] != 34 || got[1] != 33 || got[2] != 33 {
		t.Fatalf("ties should go to the earlier entry: %v", got)
	}
	if got := Allocate(10, []int64{0, 0}); got[0] != 0 || got[1] != 0 {
		t.Fatal("zero weights")
	}
	if got := Allocate(5, []int64{0, 3, 0}); got[1] != 5 {
		t.Fatalf("a zero weight got a share: %v", got)
	}
	for total := Minor(0); total < 400; total += 7 {
		for n := 1; n < 9; n++ {
			w := make([]int64, n)
			for i := range w {
				w[i] = int64((i*7919)%1000 + 1)
			}
			var sum Minor
			for _, p := range Allocate(total, w) {
				sum += p
			}
			if sum != total {
				t.Fatalf("total %d over %v adds to %d", total, w, sum)
			}
		}
	}
	// Large amounts do not overflow: ₹99 crore across 1,00,000 kg.
	parts := Allocate(9900000000, []int64{99999999999, 1})
	if parts[0]+parts[1] != 9900000000 {
		t.Fatal("overflow")
	}
}

// Risk: a falsely reassuring saving when shared costs eat a small pledge.
func TestSmallPledgeDearerThanRetailIsFlagged(t *testing.T) {
	r, id := yarn(t)
	pledge(t, r, id, "Esha", "0.5")
	v := view(t, r, id)
	esha := v.Shares[4]
	// goods 0.5/100.5 of 100.5 kg × ₹350 = ₹175; freight ≈ ₹5.97; handling ₹60 → ₹240.97 against ₹225 retail.
	if !esha.DearerThan || !strings.Contains(esha.Retail, "more than ₹225.00") || !hasWarning(v, "Esha pays more") {
		t.Fatalf("Esha: %+v warnings %v", esha, v.Warnings)
	}
	in := yarnInput()
	in.ID, in.RetailPrice = id, ""
	if _, err := r.PutBuy(in, day); err != nil {
		t.Fatal(err)
	}
	v = view(t, r, id)
	if v.Shares[0].Retail != "no retail price entered, so no saving is worked out" || v.Shares[4].DearerThan {
		t.Fatalf("without a retail price: %q", v.Shares[0].Retail)
	}
	// Tax not entered: the estimate says so and leaves it out, never shows a guessed rate.
	in.TaxRate = ""
	if _, err := r.PutBuy(in, day); err != nil {
		t.Fatal(err)
	}
	if v = view(t, r, id); v.Shares[0].TaxText != "not entered" || v.Shares[0].Tax != 0 || !strings.Contains(v.Stamp, "Tax is not entered") {
		t.Fatalf("tax not entered: %+v %q", v.Shares[0], v.Stamp)
	}
}

// Risk: a member is told they can claim credit on a pooled invoice.
func TestCreditNotesNeverPromiseCreditOnAPooledInvoice(t *testing.T) {
	r, id := yarn(t)
	const gstin = "27AAPFU0939F1ZV"
	if _, err := r.PutPledge(PledgeInput{BuyID: id, Member: "Farah", Qty: "5", OwnInvoice: true}, day); err == nil {
		t.Fatal("an own-name invoice was allowed without registration and GSTIN")
	}
	if _, err := r.PutPledge(PledgeInput{BuyID: id, Member: "Farah", Qty: "5", Registered: true, TaxID: "27AAPFU0939F1ZW"}, day); err == nil {
		t.Fatal("a GSTIN with a wrong check character was accepted")
	}
	pledge(t, r, id, "Gita", "5")
	p, _ := r.PutPledge(PledgeInput{BuyID: id, Member: "Farah", Qty: "5", Registered: true, TaxID: gstin}, day)
	v := view(t, r, id)
	notes := map[string]string{}
	for _, n := range v.Credit {
		notes[n.Who] = n.Verdict
		if !strings.Contains(n.Rule, "s.16") {
			t.Errorf("no rule shown for %s", n.Who)
		}
	}
	if !strings.HasPrefix(notes["Farah"], "Not claimable as things stand") {
		t.Fatalf("registered member on a pooled invoice: %q", notes["Farah"])
	}
	if !strings.Contains(notes["Gita"], "not GST-registered") {
		t.Fatalf("unregistered: %q", notes["Gita"])
	}
	if len(v.InvoiceLines) != 1 || !strings.Contains(v.InvoiceLines[0].BillTo, "pooled") || !strings.Contains(v.InvoiceNote, "not a prescribed form") {
		t.Fatalf("invoice request %+v", v.InvoiceLines)
	}
	if _, err := r.PutPledge(PledgeInput{BuyID: id, ID: p.ID, Member: "Farah", Qty: "5", Registered: true, TaxID: gstin, OwnInvoice: true}, day); err != nil {
		t.Fatal(err)
	}
	v = view(t, r, id)
	for _, n := range v.Credit {
		if n.Who == "Farah" && (!strings.HasPrefix(n.Verdict, "Can be claimed by Farah only on the supplier's invoice made out to GSTIN "+gstin) || strings.Contains(n.Verdict, "eligible")) {
			t.Fatalf("own invoice: %q", n.Verdict)
		}
		if strings.Contains(n.Who, "coordinator") && !strings.Contains(n.Verdict, "nobody claims") {
			t.Fatalf("unregistered coordinator: %q", n.Verdict)
		}
	}
	if len(v.InvoiceLines) != 2 || v.InvoiceLines[0].BillTo != "Farah" || v.InvoiceLines[0].GoodsText != "₹1,750.00" || v.InvoiceLines[1].QtyText != "105 kg" {
		t.Fatalf("split invoice lines %+v", v.InvoiceLines)
	}
	// A registered coordinator holds the pooled credit: the tool says so and does not decide the rest.
	in := yarnInput()
	in.ID, in.CoordinatorRegistered, in.CoordinatorTaxID = id, true, gstin
	if _, err := r.PutBuy(in, day); err != nil {
		t.Fatal(err)
	}
	v = view(t, r, id)
	last := v.Credit[len(v.Credit)-1]
	if !last.Unverified || !strings.Contains(last.Verdict, "not the members'") || !strings.Contains(last.Verdict, "tax adviser") {
		t.Fatalf("registered coordinator: %+v", last)
	}
	// The Philippines: VAT invoice with the purchaser's TIN, not the official receipt.
	r2 := New()
	ph := mustBuy(t, r2, BuyInput{Market: "PH", Material: "Abaca fibre", Unit: "kg", Coordinator: "Nena", Tiers: []TierInput{{MinQty: "20", UnitPrice: "180"}}})
	if _, err := r2.PutPledge(PledgeInput{BuyID: ph.ID, Member: "Rosa", Qty: "25", TaxID: "123-456-789-000"}, day); err != nil {
		t.Fatal("a non-VAT member with a TIN should be allowed (every taxpayer has a TIN)")
	}
	v = view(t, r2, ph.ID)
	if !strings.Contains(v.Credit[0].Verdict, "not VAT-registered") || !strings.Contains(v.Credit[0].Rule, "RA 11976") || !strings.Contains(v.Credit[0].Rule, "official receipt is not") {
		t.Fatalf("PH note: %+v", v.Credit[0])
	}
}

// Risk: an estimate passed off as final, or the quote changed after ordering.
func TestOrderFreezesQuoteAndPledges(t *testing.T) {
	r, id := yarn(t)
	if err := r.CloseBuy(id, day); err == nil {
		t.Fatal("closed without an order or invoice")
	}
	if err := r.PlaceOrder(id, day); err != nil {
		t.Fatal(err)
	}
	in := yarnInput()
	in.ID = id
	in.Tiers[0].UnitPrice = "300"
	if _, err := r.PutBuy(in, day); err == nil {
		t.Fatal("the quote changed after ordering")
	}
	if _, err := r.PutPledge(PledgeInput{BuyID: id, Member: "Late", Qty: "1"}, day); err == nil {
		t.Fatal("a pledge was added after ordering")
	}
	if err := r.Withdraw(id, r.Buys[0].Pledges[0].ID, true, day); err == nil {
		t.Fatal("a pledge was withdrawn after ordering")
	}
	v := view(t, r, id)
	if v.Stage != StageEstimate || !strings.HasPrefix(v.Stamp, "ESTIMATE") || !strings.Contains(v.Threshold.Headline, "Ordered at the 100 kg tier") {
		t.Fatalf("ordered, no invoice: %s %q", v.Stage, v.Stamp)
	}
	if err := r.CloseBuy(id, day); err == nil {
		t.Fatal("closed without the invoice")
	}
	// Freight can still change after ordering: the bill comes later.
	if err := r.SetCosts(id, []CostInput{{Label: "Freight", Amount: "1,500", Split: ByQty}}); err != nil {
		t.Fatal(err)
	}
}

// Risk: a short delivery silently spread over everyone.
func TestShortDeliveryAndInvoiceMismatchAreNamed(t *testing.T) {
	r, id := yarn(t)
	if err := r.PlaceOrder(id, day); err != nil {
		t.Fatal(err)
	}
	ps := r.Buys[0].Pledges
	err := r.RecordDelivery(DeliveryInput{BuyID: id, Ref: "INV-77", Qty: "100", Goods: "35,000", Tax: "1,750",
		Received: map[string]string{ps[0].ID: "36", ps[1].ID: "35", ps[2].ID: "20.5", ps[3].ID: "4.5"}}, day)
	if err != nil {
		t.Fatal(err)
	}
	v := view(t, r, id)
	if v.Stage != StageInvoice || !hasWarning(v, "4 kg less than invoiced") || !hasWarning(v, "about ₹1,400.00") {
		t.Fatalf("short delivery not named: %v", v.Warnings)
	}
	var sum Minor
	for _, s := range v.Shares {
		sum += s.Total
	}
	if sum != 3825000 {
		t.Fatalf("actual shares add to %d, not the invoice plus costs", sum)
	}
	if v.Shares[0].QtyText != "36 kg" || v.Shares[0].QtyNote != "pledged 40" {
		t.Fatalf("Asha row %+v", v.Shares[0])
	}
	var buf bytes.Buffer
	if err := WriteShares(&buf, v); err != nil || !strings.Contains(buf.String(), "Total,96 kg,") {
		t.Fatalf("the exported total quantity is not what was received: %v\n%s", err, buf.String())
	}
	// The invoice price differs from the ordered tier, and one received quantity is not recorded.
	if err := r.RecordDelivery(DeliveryInput{BuyID: id, Qty: "100", Goods: "36,000", Tax: "1,800", Received: map[string]string{ps[0].ID: ""}}, day); err != nil {
		t.Fatal(err)
	}
	v = view(t, r, id)
	if !hasWarning(v, "₹1,000.00 more than 100 kg at the ordered price") || !hasWarning(v, "Asha's received quantity is not recorded") {
		t.Fatalf("mismatch warnings: %v", v.Warnings)
	}
	if err := r.CloseBuy(id, day); err != nil {
		t.Fatal(err)
	}
	if v = view(t, r, id); v.Stage != StageFinal || !strings.HasPrefix(v.Stamp, "FINAL") {
		t.Fatalf("closed: %s %q", v.Stage, v.Stamp)
	}
	if err := r.RecordDelivery(DeliveryInput{BuyID: id, Qty: "1", Goods: "1", Tax: "0"}, day); err == nil {
		t.Fatal("the invoice changed after closing")
	}
	if err := r.SetCollected(id, ps[0].ID, true, day); err != nil {
		t.Fatal("collection should still be recordable after closing")
	}
}

// Trap 21: today is taken when the pledge is made; trap 22: rounded to nothing.
func TestPledgeByDateAndRoundedToNothing(t *testing.T) {
	r := New()
	in := yarnInput()
	in.PledgeBy = "2026-12-28"
	b := mustBuy(t, r, in)
	if _, err := r.PutPledge(PledgeInput{BuyID: b.ID, Member: "Asha", Qty: "1"}, day); err == nil || !strings.Contains(err.Error(), "closed on 2026-12-28") {
		t.Fatalf("pledge after the closing date: %v", err)
	}
	if _, err := r.PutPledge(PledgeInput{BuyID: b.ID, Member: "Asha", Qty: "1"}, day.AddDate(0, 0, -1)); err != nil {
		t.Fatalf("pledge on the closing date itself: %v", err)
	}
	r2 := New()
	b2 := mustBuy(t, r2, BuyInput{Market: "IN", Material: "Beads", Unit: "g", Coordinator: "L", Tiers: []TierInput{{MinQty: "1000", UnitPrice: "0.01"}}})
	pledge(t, r2, b2.ID, "Big", "1,000")
	pledge(t, r2, b2.ID, "Tiny", "0.001")
	if v := view(t, r2, b2.ID); !hasWarning(v, "Tiny's share rounds to ₹0.00") {
		t.Fatalf("rounded to nothing was silent: %v", v.Warnings)
	}
}

// Trap 21: the unit cannot change under existing pledges; pickups must match.
func TestContextCannotChangeUnderPledges(t *testing.T) {
	r, id := yarn(t)
	in := yarnInput()
	in.ID, in.Unit = id, "g"
	if _, err := r.PutBuy(in, day); err == nil || !strings.Contains(err.Error(), "pledged in kg") {
		t.Fatalf("unit changed under pledges: %v", err)
	}
	in.Unit, in.Pickups = "kg", []string{"Ward 4 hall", "Bus stand"}
	if _, err := r.PutBuy(in, day); err != nil {
		t.Fatal(err)
	}
	p := r.Buys[0].Pledges[0]
	if _, err := r.PutPledge(PledgeInput{BuyID: id, ID: p.ID, Member: p.Member, Qty: "40", Pickup: "somewhere"}, day); err == nil {
		t.Fatal("an unknown pickup point was accepted")
	}
	if _, err := r.PutPledge(PledgeInput{BuyID: id, ID: p.ID, Member: p.Member, Qty: "40", Pickup: "ward 4  HALL"}, day); err != nil {
		t.Fatal(err)
	}
	if r.Buys[0].Pledges[0].Pickup != "Ward 4 hall" {
		t.Fatal("pickup not matched to the listed spelling")
	}
	in.Pickups = []string{"Bus stand"}
	if _, err := r.PutBuy(in, day); err == nil || !strings.Contains(err.Error(), "still chosen by Asha") {
		t.Fatalf("a chosen pickup point was removed: %v", err)
	}
	if _, err := r.PutBuy(BuyInput{Market: "IN", Material: "x", Unit: "kg", Coordinator: "c", Tiers: []TierInput{{MinQty: "5", UnitPrice: "1"}, {MinQty: "5.000", UnitPrice: "2"}}}, day); err == nil {
		t.Fatal("two tiers at one quantity")
	}
}

func TestCSVExports(t *testing.T) {
	r, id := yarn(t)
	pledge(t, r, id, "=HYPERLINK(1)", "1")
	v := view(t, r, id)
	var buf bytes.Buffer
	if err := WriteShares(&buf, v); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "'=HYPERLINK") || !strings.Contains(out, "ESTIMATE") || !strings.Contains(out, "Total") {
		t.Fatalf("shares csv:\n%s", out)
	}
	buf.Reset()
	if err := WriteInvoiceRequest(&buf, v); err != nil || !strings.Contains(buf.String(), "not a prescribed form") {
		t.Fatalf("invoice request csv: %v\n%s", err, buf.String())
	}
	buf.Reset()
	if err := WritePickups(&buf, v); err != nil || !strings.Contains(buf.String(), "No pickup point chosen total") {
		t.Fatalf("pickups csv: %v\n%s", err, buf.String())
	}
}

// All-units tiers have a cliff: just below a tier, ordering up to the tier
// can cost less in total. 44.5 kg at 210 is 9,345.00; 50 kg at 180 is
// 9,000.00. The threshold must say so, not only "5.5 kg more".
func TestNextTierCheaperInTotalIsSaid(t *testing.T) {
	r := New()
	b := mustBuy(t, r, BuyInput{Market: "IN", Material: "Glaze", Unit: "kg", Coordinator: "Ravi",
		Tiers: []TierInput{{MinQty: "25", UnitPrice: "210"}, {MinQty: "50", UnitPrice: "180"}}})
	pledge(t, r, b.ID, "Meena", "20")
	pledge(t, r, b.ID, "Farida", "24.5")
	th := view(t, r, b.ID).Threshold
	if !strings.Contains(th.Next, "5.5 kg more") || !strings.Contains(th.Next, "₹9,000.00") || !strings.Contains(th.Next, "₹9,345.00") {
		t.Fatalf("next tier line: %q", th.Next)
	}
	// Far below the next tier, topping up costs more: no such sentence.
	r2 := New()
	b2 := mustBuy(t, r2, BuyInput{Market: "IN", Material: "Glaze", Unit: "kg", Coordinator: "Ravi",
		Tiers: []TierInput{{MinQty: "25", UnitPrice: "210"}, {MinQty: "50", UnitPrice: "180"}}})
	pledge(t, r2, b2.ID, "Meena", "30")
	if th := view(t, r2, b2.ID).Threshold; strings.Contains(th.Next, "less") || strings.Contains(th.Next, "no more") {
		t.Fatalf("claimed a cheaper top-up at 30 kg: %q", th.Next)
	}
}

// "A. Rao" and "Asha Rao" with no contact given are probably one member
// counted twice (trap 20): the tool must name them beside the total.
func TestInitialAndFullNameAreFlagged(t *testing.T) {
	r, id := yarn(t)
	pledge(t, r, id, "Asha Rao", "1")
	pledge(t, r, id, "A. Rao", "1")
	pledge(t, r, id, "Ravi Rao", "1") // same surname, different initial: not flagged
	v := view(t, r, id)
	if !hasWarning(v, "Asha Rao and A. Rao") {
		t.Fatalf("look-alike names not flagged: %v", v.Warnings)
	}
	if hasWarning(v, "Ravi Rao") {
		t.Fatalf("different initials flagged: %v", v.Warnings)
	}
}
