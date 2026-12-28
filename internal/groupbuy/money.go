package groupbuy

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Minor is an amount of money in the market's minor unit: paise for rupees,
// centavos for pesos. No float ever touches money in this tool.
type Minor int64

// Milli is a quantity in thousandths of the buy's own unit: 1500 is 1.5 kg
// when the unit is kg. Three places reach the gram on a kilo.
type Milli int64

var (
	// 1,00,000 and 12,34,567.50: Indian grouping, threes at the right, twos above.
	indianGroups = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`)
	// 100,000 and 1,234,567: international grouping.
	intlGroups = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)
)

// dropCommas removes thousands separators only where they are well formed in
// the Indian or the international grouping. Stripping every comma read "1,5" as
// 15 and "1,00,00" as 10,000 in earlier tools; anything else is refused.
func dropCommas(s string) (string, error) {
	whole, frac, _ := strings.Cut(s, ".")
	if strings.Contains(frac, ",") {
		return "", fmt.Errorf("a comma after the decimal point is not read")
	}
	if !strings.Contains(whole, ",") {
		return s, nil
	}
	if !indianGroups.MatchString(whole) && !intlGroups.MatchString(whole) {
		return "", fmt.Errorf("commas only as thousands separators, as in 1,00,000 or 100,000 (a decimal comma such as 1,5 is not read: type 1.5)")
	}
	return strings.ReplaceAll(s, ",", ""), nil
}

// parseFixed reads a non-negative decimal with at most places decimals into an
// integer scaled by 10^places. Extra places are refused, never rounded.
func parseFixed(s string, places int) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("it is empty")
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		return 0, fmt.Errorf("give it without a sign")
	}
	whole, frac, dotted := strings.Cut(s, ".")
	if dotted && frac == "" {
		return 0, fmt.Errorf("nothing after the decimal point")
	}
	if len(frac) > places {
		return 0, fmt.Errorf("at most %d decimal places", places)
	}
	if whole == "" {
		whole = "0"
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("only digits, thousands commas and one decimal point")
			}
		}
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("too large")
	}
	frac += strings.Repeat("0", places-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("too large")
	}
	return n, nil
}

func cleanNumber(raw string, prefixes ...string) string {
	s := strings.TrimSpace(raw)
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			s = strings.TrimSpace(strings.TrimPrefix(s, p))
			break
		}
	}
	return s
}

// ParseMoney reads "1,25,000.50", "₹380", "PHP 1,250" into minor units.
func ParseMoney(raw string) (Minor, error) {
	s := cleanNumber(raw, "₹", "Rs.", "Rs", "INR", "₱", "PHP", "P")
	s, err := dropCommas(s)
	if err == nil {
		var n int64
		n, err = parseFixed(s, 2)
		if err == nil {
			return Minor(n), nil
		}
	}
	return 0, fmt.Errorf("%q is not an amount: %v", raw, err)
}

// ParseQty reads "1.5" into 1500 thousandths of the unit.
func ParseQty(raw string) (Milli, error) {
	s, err := dropCommas(strings.TrimSpace(raw))
	if err == nil {
		var n int64
		n, err = parseFixed(s, 3)
		if err == nil {
			return Milli(n), nil
		}
	}
	return 0, fmt.Errorf("%q is not a quantity: %v", raw, err)
}

// ParseRate reads a percentage such as "5" or "12.5" into basis points.
func ParseRate(raw string) (int64, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	n, err := parseFixed(s, 2)
	if err != nil {
		return 0, fmt.Errorf("%q is not a percentage: %v", raw, err)
	}
	if n > 10000 {
		return 0, fmt.Errorf("%q is more than 100%%", raw)
	}
	return n, nil
}

// halfUp divides a non-negative numerator by den, rounding half up.
func halfUp(num, den *big.Int) int64 {
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Mul(r, big.NewInt(2)).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	return q.Int64()
}

// Times is quantity × unit price, rounded half up to the minor unit.
func Times(q Milli, price Minor) Minor {
	num := new(big.Int).Mul(big.NewInt(int64(q)), big.NewInt(int64(price)))
	return Minor(halfUp(num, big.NewInt(1000)))
}

// ApplyRate is amount × basis points, rounded half up to the minor unit.
func ApplyRate(amount Minor, bp int64) Minor {
	num := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(bp))
	return Minor(halfUp(num, big.NewInt(10000)))
}

// Allocate splits total across weights so the parts add up to total exactly.
// Each part is first rounded down; the minor units left over go one each to
// the largest remainders, ties to the earlier entry (the earlier pledge). If
// every weight is zero nothing can be split and every part is zero.
func Allocate(total Minor, weights []int64) []Minor {
	out := make([]Minor, len(weights))
	sum := big.NewInt(0)
	for _, w := range weights {
		sum.Add(sum, big.NewInt(w))
	}
	if sum.Sign() == 0 || total <= 0 {
		return out
	}
	rems := make([]*big.Int, len(weights))
	given := int64(0)
	for i, w := range weights {
		num := new(big.Int).Mul(big.NewInt(int64(total)), big.NewInt(w))
		q, r := new(big.Int).QuoRem(num, sum, new(big.Int))
		out[i] = Minor(q.Int64())
		rems[i] = r
		given += q.Int64()
	}
	for left := int64(total) - given; left > 0; left-- {
		best := -1
		for i := range weights {
			if weights[i] == 0 {
				continue
			}
			if best < 0 || rems[i].Cmp(rems[best]) > 0 {
				best = i
			}
		}
		out[best]++
		rems[best] = big.NewInt(-1)
	}
	return out
}

// Format renders an amount with the market's symbol and grouping:
// ₹1,23,456.78 in India, ₱123,456.78 in the Philippines.
func Format(m Market, v Minor) string {
	sign, n := "", int64(v)
	if n < 0 {
		sign, n = "-", -n
	}
	whole := strconv.FormatInt(n/100, 10)
	if m == India {
		whole = groupIndian(whole)
	} else {
		whole = groupIntl(whole)
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, m.Symbol(), whole, n%100)
}

// FormatQty renders the shortest exact decimal: 1500 → "1.5", 2000 → "2".
func FormatQty(q Milli) string {
	sign, v := "", int64(q)
	if v < 0 {
		sign, v = "-", -v
	}
	out := groupIntl(strconv.FormatInt(v/1000, 10))
	if frac := v % 1000; frac != 0 {
		out += strings.TrimRight(fmt.Sprintf(".%03d", frac), "0")
	}
	return sign + out
}

// FormatRate renders basis points as "5%" or "12.5%".
func FormatRate(bp int64) string {
	out := strconv.FormatInt(bp/100, 10)
	if f := bp % 100; f != 0 {
		out += strings.TrimRight(fmt.Sprintf(".%02d", f), "0")
	}
	return out + "%"
}

func groupIntl(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func groupIndian(s string) string {
	if len(s) <= 3 {
		return s
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	for i := len(head) - 2; i > 0; i -= 2 {
		head = head[:i] + "," + head[i:]
	}
	return head + "," + tail
}
