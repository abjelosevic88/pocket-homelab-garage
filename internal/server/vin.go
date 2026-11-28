package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// VINDecodeResult is returned by GET /api/v1/vin/{vin}.
type VINDecodeResult struct {
	VIN          string `json:"vin"`
	Valid        bool   `json:"valid"`
	CheckDigitOK bool   `json:"check_digit_ok"`
	Year         int    `json:"year,omitempty"`
	Make         string `json:"make,omitempty"`
	Model        string `json:"model,omitempty"`
	Trim         string `json:"trim,omitempty"`
	FuelType     string `json:"fuel_type,omitempty"`
	Engine       string `json:"engine,omitempty"`
	BodyClass    string `json:"body_class,omitempty"`
	Country      string `json:"country,omitempty"`
	Source       string `json:"source"`
}

func (s *Server) handleDecodeVIN(w http.ResponseWriter, r *http.Request) {
	vin := strings.ToUpper(strings.TrimSpace(chi.URLParam(r, "vin")))
	if len(vin) != 17 {
		writeErr(w, http.StatusBadRequest, "VIN must be exactly 17 characters")
		return
	}
	if strings.ContainsAny(vin, "IOQ") {
		writeErr(w, http.StatusBadRequest, "VIN cannot contain letters I, O or Q")
		return
	}
	res := decodeVINLocal(vin)
	if online, ok := decodeVINNHTSA(r.Context(), vin); ok {
		if online.Make != "" {
			res.Make = online.Make
		}
		if online.Model != "" {
			res.Model = online.Model
		}
		if online.Year > 0 {
			res.Year = online.Year
		}
		if online.Trim != "" {
			res.Trim = online.Trim
		}
		if online.FuelType != "" {
			res.FuelType = online.FuelType
		}
		if online.Engine != "" {
			res.Engine = online.Engine
		}
		if online.BodyClass != "" {
			res.BodyClass = online.BodyClass
		}
		res.Source = "nhtsa+local"
	}
	writeJSON(w, http.StatusOK, res)
}

var wmiTable = map[string]struct{ make, country string }{
	"TMB": {"Škoda", "Czech Republic"},
	"TMP": {"Škoda", "Czech Republic"},
	"WVW": {"Volkswagen", "Germany"},
	"WV1": {"Volkswagen", "Germany"},
	"WV2": {"Volkswagen", "Germany"},
	"WAU": {"Audi", "Germany"},
	"WUA": {"Audi", "Germany"},
	"WBA": {"BMW", "Germany"},
	"WBS": {"BMW", "Germany"},
	"WBY": {"BMW", "Germany"},
	"WDB": {"Mercedes-Benz", "Germany"},
	"WDD": {"Mercedes-Benz", "Germany"},
	"W1K": {"Mercedes-Benz", "Germany"},
	"W1N": {"Mercedes-Benz", "Germany"},
	"WP0": {"Porsche", "Germany"},
	"WP1": {"Porsche", "Germany"},
	"W0L": {"Opel", "Germany"},
	"W0V": {"Opel", "Germany"},
	"WF0": {"Ford", "Germany"},
	"VSS": {"SEAT", "Spain"},
	"VF1": {"Renault", "France"},
	"VF3": {"Peugeot", "France"},
	"VF7": {"Citroën", "France"},
	"VR3": {"Peugeot", "France"},
	"VR7": {"Citroën", "France"},
	"ZFA": {"Fiat", "Italy"},
	"ZAR": {"Alfa Romeo", "Italy"},
	"YV1": {"Volvo", "Sweden"},
	"UU1": {"Dacia", "Romania"},
	"JTD": {"Toyota", "Japan"},
	"JTE": {"Toyota", "Japan"},
	"SB1": {"Toyota", "United Kingdom"},
	"NMT": {"Toyota", "Turkey"},
	"JHM": {"Honda", "Japan"},
	"JMZ": {"Mazda", "Japan"},
	"JF1": {"Subaru", "Japan"},
	"JN1": {"Nissan", "Japan"},
	"SJN": {"Nissan", "United Kingdom"},
	"KMH": {"Hyundai", "South Korea"},
	"TMA": {"Hyundai", "Czech Republic"},
	"KNA": {"Kia", "South Korea"},
	"U5Y": {"Kia", "Slovakia"},
	"5YJ": {"Tesla", "United States"},
	"XP7": {"Tesla", "Germany"},
	"LRW": {"Tesla", "China"},
	"1FA": {"Ford", "United States"},
	"1G1": {"Chevrolet", "United States"},
	"2HG": {"Honda", "Canada"},
	"SAL": {"Land Rover", "United Kingdom"},
	"SAJ": {"Jaguar", "United Kingdom"},
	"TRU": {"Audi", "Hungary"},
	"TSM": {"Suzuki", "Hungary"},
}

var vinYearCode = map[byte]int{
	'A': 2010, 'B': 2011, 'C': 2012, 'D': 2013, 'E': 2014, 'F': 2015, 'G': 2016, 'H': 2017,
	'J': 2018, 'K': 2019, 'L': 2020, 'M': 2021, 'N': 2022, 'P': 2023, 'R': 2024, 'S': 2025,
	'T': 2026, 'V': 2027, 'W': 2028, 'X': 2029, 'Y': 2030,
	'1': 2001, '2': 2002, '3': 2003, '4': 2004, '5': 2005, '6': 2006, '7': 2007, '8': 2008, '9': 2009,
}

func decodeVINLocal(vin string) VINDecodeResult {
	res := VINDecodeResult{VIN: vin, Valid: true, Source: "local"}
	if info, ok := wmiTable[vin[:3]]; ok {
		res.Make = info.make
		res.Country = info.country
	}
	if y, ok := vinYearCode[vin[9]]; ok {
		if y > time.Now().Year()+1 {
			y -= 30
		}
		res.Year = y
	}
	res.CheckDigitOK = vinCheckDigitValid(vin)
	return res
}

func vinCheckDigitValid(vin string) bool {
	if len(vin) != 17 {
		return false
	}
	trans := map[byte]int{
		'A': 1, 'B': 2, 'C': 3, 'D': 4, 'E': 5, 'F': 6, 'G': 7, 'H': 8,
		'J': 1, 'K': 2, 'L': 3, 'M': 4, 'N': 5, 'P': 7, 'R': 9,
		'S': 2, 'T': 3, 'U': 4, 'V': 5, 'W': 6, 'X': 7, 'Y': 8, 'Z': 9,
	}
	weights := [17]int{8, 7, 6, 5, 4, 3, 2, 10, 0, 9, 8, 7, 6, 5, 4, 3, 2}
	sum := 0
	for i := 0; i < 17; i++ {
		c := vin[i]
		var val int
		if c >= '0' && c <= '9' {
			val = int(c - '0')
		} else if v, ok := trans[c]; ok {
			val = v
		} else {
			return false
		}
		sum += val * weights[i]
	}
	rem := sum % 11
	expected := byte('0' + rem)
	if rem == 10 {
		expected = 'X'
	}
	return vin[8] == expected
}

func decodeVINNHTSA(ctx context.Context, vin string) (VINDecodeResult, bool) {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "https://vpic.nhtsa.dot.gov/api/vehicles/DecodeVinValues/"+vin+"?format=json", nil)
	if err != nil {
		return VINDecodeResult{}, false
	}
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return VINDecodeResult{}, false
	}
	defer resp.Body.Close()
	var payload struct {
		Results []struct {
			Make           string `json:"Make"`
			Model          string `json:"Model"`
			ModelYear      string `json:"ModelYear"`
			Trim           string `json:"Trim"`
			FuelTypePrim   string `json:"FuelTypePrimary"`
			DisplacementL  string `json:"DisplacementL"`
			BodyClass      string `json:"BodyClass"`
			EngineModel    string `json:"EngineModel"`
			EngineCylinder string `json:"EngineCylinders"`
		} `json:"Results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || len(payload.Results) == 0 {
		return VINDecodeResult{}, false
	}
	r := payload.Results[0]
	var out VINDecodeResult
	out.Make = strings.TrimSpace(r.Make)
	out.Model = strings.TrimSpace(r.Model)
	out.Trim = strings.TrimSpace(r.Trim)
	out.BodyClass = strings.TrimSpace(r.BodyClass)
	if r.ModelYear != "" {
		y := 0
		for _, ch := range r.ModelYear {
			if ch >= '0' && ch <= '9' {
				y = y*10 + int(ch-'0')
			}
		}
		if y >= 1980 && y <= 2100 {
			out.Year = y
		}
	}
	ft := strings.ToLower(r.FuelTypePrim)
	switch {
	case strings.Contains(ft, "diesel"):
		out.FuelType = "diesel"
	case strings.Contains(ft, "electric") && strings.Contains(ft, "gas"):
		out.FuelType = "hybrid"
	case strings.Contains(ft, "electric"):
		out.FuelType = "electric"
	case strings.Contains(ft, "gas") || strings.Contains(ft, "petrol"):
		out.FuelType = "petrol"
	case strings.Contains(ft, "lpg") || strings.Contains(ft, "propane"):
		out.FuelType = "lpg"
	}
	eng := []string{}
	if r.DisplacementL != "" && r.DisplacementL != "0" {
		eng = append(eng, r.DisplacementL+"L")
	}
	if r.EngineModel != "" {
		eng = append(eng, r.EngineModel)
	}
	out.Engine = strings.Join(eng, " ")
	if out.Make == "" && out.Model == "" {
		return VINDecodeResult{}, false
	}
	return out, true
}
