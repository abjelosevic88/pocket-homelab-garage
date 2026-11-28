package server

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-garage/internal/currency"
)

// ReceiptScanResult holds structured fields extracted from a receipt image or text.
type ReceiptScanResult struct {
	OCRAvailable bool     `json:"ocr_available"`
	RawText      string   `json:"raw_text,omitempty"`
	Date         string   `json:"date,omitempty"`
	Cost         int64    `json:"cost,omitempty"`
	Currency     string   `json:"currency,omitempty"`
	Volume       float64  `json:"volume,omitempty"`
	PricePer     float64  `json:"price_per,omitempty"`
	Odometer     float64  `json:"odometer,omitempty"`
	Station      string   `json:"station,omitempty"`
	Vendor       string   `json:"vendor,omitempty"`
	Description  string   `json:"description,omitempty"`
	Grade        string   `json:"grade,omitempty"`
	Notes        string   `json:"notes,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

func (s *Server) handleReceiptScan(w http.ResponseWriter, r *http.Request) {
	if !s.canEdit(w, r) {
		return
	}
	v := vehicleFrom(r.Context()).vehicle
	ct := r.Header.Get("Content-Type")
	var rawText string
	ocrOK := false
	var warnings []string

	if strings.HasPrefix(ct, "application/json") {
		var in struct {
			Text string `json:"text"`
		}
		if err := decode(r, &in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		rawText = in.Text
		ocrOK = true
	} else {
		b, name, mime, err := s.readUpload(r, "file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "upload failed: "+err.Error())
			return
		}
		if len(b) == 0 {
			writeErr(w, http.StatusBadRequest, "empty file")
			return
		}
		if strings.HasPrefix(mime, "text/") || strings.HasSuffix(strings.ToLower(name), ".txt") {
			rawText = string(b)
			ocrOK = true
		} else {
			txt, available, ocrErr := runLocalOCR(r.Context(), b, filepath.Ext(name))
			ocrOK = available
			if !available {
				warnings = append(warnings, "OCR engine (tesseract) is not installed on this server; file can still be attached as a receipt.")
			} else if ocrErr != nil {
				warnings = append(warnings, "Could not read text from image: "+ocrErr.Error())
			} else {
				rawText = txt
			}
		}
	}

	res := parseReceiptText(rawText, v.Currency)
	res.OCRAvailable = ocrOK
	res.Warnings = append(res.Warnings, warnings...)
	writeJSON(w, http.StatusOK, res)
}

func runLocalOCR(ctx context.Context, data []byte, ext string) (string, bool, error) {
	bin, err := exec.LookPath("tesseract")
	if err != nil {
		return "", false, nil
	}
	if ext == "" || len(ext) > 6 {
		ext = ".img"
	}
	tmp, err := os.CreateTemp("", "pg-receipt-*"+ext)
	if err != nil {
		return "", true, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", true, err
	}
	tmp.Close()

	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, tmpPath, "stdout", "--psm", "6")
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", true, err
	}
	return out.String(), true, nil
}

var (
	knownStations = []string{
		"Nestro Petrol", "Nestro", "Energopetrol", "Hifa Petrol", "Hifa Oil", "Hifa",
		"Gazprom", "NIS Petrol", "INA", "Shell", "OMV", "Petrol", "MOL", "BP", "Esso",
		"Aral", "TotalEnergies", "Total", "Lukoil", "Eko", "Knez Petrol", "Super Petrol",
		"Brčko Gas", "Brcko Gas", "Nešković", "Neskovic", "BMB Delta", "Tifon", "Crodux",
		"Ionity", "Tesla Supercharger",
	}
	reISODate   = regexp.MustCompile(`\b(20\d{2})[-./](\d{1,2})[-./](\d{1,2})\b`)
	reEUDate    = regexp.MustCompile(`\b(\d{1,2})[./-](\d{1,2})[./-](20\d{2})\b`)
	reTotalLine = regexp.MustCompile(`(?i)(?:ukupno|total|za\s+platiti|za\s+uplatu|iznos|summe|gesamt|amount\s+due|grand\s+total)[^\d]{0,18}(\d{1,6}[.,]\d{2})\b`)
	reLitrePair = regexp.MustCompile(`(?i)(\d{1,3}[.,]\d{2,3})\s*(?:l|lit|litr[ae]?|kwh)?\s*[x×*]\s*(\d{1,3}[.,]\d{2,3})`)
	reVolume    = regexp.MustCompile(`(?i)\b(\d{1,3}[.,]\d{2,3})\s*(?:l|lit|litr[ae]?|kwh)\b`)
	rePricePer  = regexp.MustCompile(`(?i)\b(\d{1,2}[.,]\d{2,3})\s*(?:km|bam|eur|€|usd|\$|rsd|hrk)?\s*/\s*(?:l|lit|kwh)\b`)
	reOdometer  = regexp.MustCompile(`(?i)(?:km|odo|odometer|kilomet[ar]+)[\s:#-]{0,6}(\d{4,7})\b`)
	reGrade     = regexp.MustCompile(`(?i)\b(euro\s*dizel|eurodiesel|dizel|diesel|bmb\s*95|bmb\s*98|bmb\s*100|super\s*95|super\s*98|super\s*100|benzin\s*95|e10|e5|lpg|autoplin|adblue)\b`)
	reMoneyNum  = regexp.MustCompile(`\b(\d{1,6}[.,]\d{2})\b`)
)

func parseFloatFlex(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func parseReceiptText(text, defaultCur string) ReceiptScanResult {
	res := ReceiptScanResult{RawText: strings.TrimSpace(text), Currency: defaultCur}
	if res.RawText == "" {
		return res
	}
	upper := strings.ToUpper(res.RawText)

	// Currency detection
	switch {
	case strings.Contains(upper, "BAM") || regexp.MustCompile(`\bKM\b`).MatchString(upper):
		res.Currency = "BAM"
	case strings.Contains(upper, "EUR") || strings.Contains(res.RawText, "€"):
		res.Currency = "EUR"
	case strings.Contains(upper, "RSD"):
		res.Currency = "RSD"
	case strings.Contains(upper, "USD") || strings.Contains(res.RawText, "$"):
		res.Currency = "USD"
	case strings.Contains(upper, "GBP") || strings.Contains(res.RawText, "£"):
		res.Currency = "GBP"
	case strings.Contains(upper, "CHF"):
		res.Currency = "CHF"
	}
	if !currency.Valid(res.Currency) {
		res.Currency = defaultCur
	}
	dec := currency.Decimals(res.Currency)
	pow := math.Pow10(dec)

	// Date
	if m := reISODate.FindStringSubmatch(res.RawText); len(m) == 4 {
		y, mo, d := m[1], pad2(m[2]), pad2(m[3])
		cand := y + "-" + mo + "-" + d
		if validDate(cand) {
			res.Date = cand
		}
	} else if m := reEUDate.FindStringSubmatch(res.RawText); len(m) == 4 {
		d, mo, y := pad2(m[1]), pad2(m[2]), m[3]
		cand := y + "-" + mo + "-" + d
		if validDate(cand) {
			res.Date = cand
		}
	}

	// Station / vendor
	low := strings.ToLower(res.RawText)
	for _, st := range knownStations {
		if strings.Contains(low, strings.ToLower(st)) {
			res.Station = st
			res.Vendor = st
			break
		}
	}
	if res.Vendor == "" {
		// Use first non-empty meaningful line as vendor candidate
		for _, line := range strings.Split(res.RawText, "\n") {
			l := strings.TrimSpace(line)
			if len(l) >= 3 && len(l) <= 60 && !regexp.MustCompile(`^\d+[\d\s.,:/-]*$`).MatchString(l) {
				res.Vendor = l
				break
			}
		}
	}

	// Fuel grade
	if m := reGrade.FindStringSubmatch(res.RawText); len(m) == 2 {
		res.Grade = strings.TrimSpace(m[1])
	}

	// Volume x price pair (very common on Balkan & EU fuel receipts: "37.67 x 3.85")
	if m := reLitrePair.FindStringSubmatch(res.RawText); len(m) == 3 {
		a := parseFloatFlex(m[1])
		b := parseFloatFlex(m[2])
		if a > 0 && b > 0 {
			// Usually the larger number (or first if > 5) is litres, smaller is unit price
			if a >= b && b < 25 {
				res.Volume = a
				res.PricePer = b * pow
			} else if b > a && a < 25 {
				res.Volume = b
				res.PricePer = a * pow
			} else {
				res.Volume = a
				res.PricePer = b * pow
			}
		}
	}
	if res.Volume == 0 {
		if m := reVolume.FindStringSubmatch(res.RawText); len(m) == 2 {
			res.Volume = parseFloatFlex(m[1])
		}
	}
	if res.PricePer == 0 {
		if m := rePricePer.FindStringSubmatch(res.RawText); len(m) == 2 {
			res.PricePer = parseFloatFlex(m[1]) * pow
		}
	}

	// Total cost
	if m := reTotalLine.FindStringSubmatch(res.RawText); len(m) == 2 {
		tot := parseFloatFlex(m[1])
		if tot > 0 {
			res.Cost = int64(math.Round(tot * pow))
		}
	}
	if res.Cost == 0 && res.Volume > 0 && res.PricePer > 0 {
		res.Cost = int64(math.Round(res.Volume * res.PricePer))
	}
	if res.Cost == 0 {
		// Fall back to the largest 2-decimal number on the receipt
		var best float64
		for _, m := range reMoneyNum.FindAllStringSubmatch(res.RawText, -1) {
			v := parseFloatFlex(m[1])
			if v > best && v < 100000 {
				best = v
			}
		}
		if best > 0 {
			res.Cost = int64(math.Round(best * pow))
		}
	}
	if res.Volume > 0 && res.Cost > 0 && res.PricePer == 0 {
		res.PricePer = float64(res.Cost) / res.Volume
	}

	// Odometer
	if m := reOdometer.FindStringSubmatch(res.RawText); len(m) == 2 {
		if o, err := strconv.ParseFloat(m[1], 64); err == nil && o >= 1000 && o <= 2000000 {
			res.Odometer = o
		}
	}

	return res
}

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}
