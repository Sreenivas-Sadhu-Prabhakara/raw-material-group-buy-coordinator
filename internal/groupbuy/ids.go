package groupbuy

import (
	"fmt"
	"regexp"
	"strings"
)

// These checks catch typing mistakes in a tax number before it goes on an
// invoice request: a GSTIN with one wrong character puts the credit on nobody.
// They check shape only; they cannot tell you a number is registered.
// Copied from the Open MSME cluster-shared-order-splitter.

var (
	gstinShape = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$`)
	phTINShape = regexp.MustCompile(`^[0-9]{9}([0-9]{3}|[0-9]{5})?$`)
)

const base36 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// CheckGSTIN validates the shape and the base-36 check character of a GSTIN.
func CheckGSTIN(gstin string) error {
	g := strings.ToUpper(strings.TrimSpace(gstin))
	if !gstinShape.MatchString(g) {
		return fmt.Errorf("GSTIN %q does not have the 15-character shape (state code, PAN, entity, Z, check)", gstin)
	}
	if want := gstinCheckChar(g[:14]); g[14] != want {
		return fmt.Errorf("GSTIN %q fails its check character (expected %c at the end); look for a typing mistake", gstin, want)
	}
	return nil
}

func gstinCheckChar(first14 string) byte {
	sum := 0
	for i := 0; i < 14; i++ {
		value := strings.IndexByte(base36, first14[i])
		product := value * (i%2 + 1)
		sum += product/36 + product%36
	}
	return base36[(36-sum%36)%36]
}

// CheckPHTIN validates the shape of a Philippine TIN: nine digits, optionally
// followed by a three- or five-digit branch code, with or without dashes.
func CheckPHTIN(tin string) error {
	digits := strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(tin))
	if !phTINShape.MatchString(digits) {
		return fmt.Errorf("TIN %q is not nine digits with an optional three- or five-digit branch code", tin)
	}
	return nil
}

// CheckTaxID applies the market's check. Empty is fine.
func CheckTaxID(m Market, id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	if m == Philippines {
		return CheckPHTIN(id)
	}
	return CheckGSTIN(id)
}

// NormaliseName folds case, spaces and punctuation so "Asha Rao", "asha  rao"
// and "Asha.Rao" are seen as one member and cannot pledge twice.
func NormaliseName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}
