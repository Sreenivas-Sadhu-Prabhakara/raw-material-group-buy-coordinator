package groupbuy

import (
	"encoding/csv"
	"io"
	"strings"
)

// safe stops a cell being read as a spreadsheet formula when the file is
// opened: a member's name is whatever was typed.
func safe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func writeAll(w io.Writer, rows [][]string) error {
	out := csv.NewWriter(w)
	for _, row := range rows {
		for i := range row {
			row[i] = safe(row[i])
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteShares is the transparent split: every member, every part, and how it
// was worked out, with the stamp that says whether it is an estimate.
func WriteShares(w io.Writer, v View) error {
	head := []string{"Member", "Quantity", "Goods", v.Buy.Market.TaxName()}
	head = append(head, v.CostLabels...)
	head = append(head, "Share", "Against retail", "Pickup")
	rows := [][]string{{v.Buy.Material + " group-buy"}, {v.Stamp}, head}
	for _, r := range v.Shares {
		row := []string{r.Member, r.QtyText, r.GoodsText, r.TaxText}
		row = append(row, r.CostTexts...)
		rows = append(rows, append(row, r.TotalText, r.Retail, r.Pickup))
	}
	qty := v.Threshold.TotalText
	if v.ReceivedTotal != "" { // after delivery the split is by what was received, not pledged
		qty = v.ReceivedTotal + " " + v.Buy.Unit
	}
	total := []string{"Total", qty, v.GoodsTotal, v.TaxTotal}
	total = append(total, v.CostTotals...)
	rows = append(rows, append(total, v.GrandTotal, "", ""), []string{v.SplitRule})
	for _, warn := range v.Warnings {
		rows = append(rows, []string{"Warning: " + warn})
	}
	return writeAll(w, rows)
}

// WriteInvoiceRequest is the ONE place the invoice request layout lives. It is
// this tool's own working layout, not a prescribed form, and says so on top.
func WriteInvoiceRequest(w io.Writer, v View) error {
	rows := [][]string{
		{"Invoice request: " + v.Buy.Material + " from " + v.Buy.Supplier},
		{v.InvoiceNote},
		{"Bill to", v.Buy.Market.TaxIDName(), "Quantity", "Unit price before tax", "Goods value", v.Buy.Market.TaxName(), "Members on this invoice"},
	}
	for _, l := range v.InvoiceLines {
		rows = append(rows, []string{l.BillTo, l.TaxID, l.QtyText, l.PriceText, l.GoodsText, l.TaxText, l.Members})
	}
	return writeAll(w, rows)
}

// WritePickups is one list per pickup point.
func WritePickups(w io.Writer, v View) error {
	rows := [][]string{{v.Buy.Material + " pickup lists"}, {v.Stamp}, {"Pickup point", "Member", "Quantity", "Share", "Collected on"}}
	for _, g := range v.Pickups {
		for _, r := range g.Rows {
			rows = append(rows, []string{g.Point, r.Member, r.QtyText, r.TotalText, r.Collected})
		}
		rows = append(rows, []string{g.Point + " total", "", g.Qty, g.Due, ""})
	}
	return writeAll(w, rows)
}
