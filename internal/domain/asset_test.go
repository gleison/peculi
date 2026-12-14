package domain

import "testing"

func TestCDBContractChronology(t *testing.T) {
	c := Contract{Kind: AssetCDB, Issuer: "Banco", ContractedOn: "2030-01-02", Maturity: "2030-01-01", Indexer: IndexerCDIPercent, Rate: "100", RateUnit: RateUnitPercentCDI, Convention: "CDI"}
	if c.Validate(AssetCDB) == nil {
		t.Fatal("accepted maturity before contracting")
	}
	c.Maturity = c.ContractedOn
	if err := c.Validate(AssetCDB); err != nil {
		t.Fatalf("same-day maturity rejected: %v", err)
	}
}

func TestInvestmentValuationMatrix(t *testing.T) {
	for _, class := range []AssetClass{AssetACAO, AssetFII, AssetETF, AssetSTOCK, AssetREIT} {
		asset := Asset{Class: class, Name: "Asset", Currency: USD, Exchange: "NYSE", Symbol: "ABC"}
		for _, method := range []ValuationMethod{ValuationMANUAL, ValuationCOTACAO} {
			if err := (Investment{Code: "x", Asset: asset, CategoryID: 1, Method: method}).Validate(); err != nil {
				t.Fatalf("%s/%s: %v", class, method, err)
			}
		}
		if (Investment{Code: "x", Asset: asset, CategoryID: 1, Method: ValuationESTIMATIVA}).Validate() == nil {
			t.Fatalf("accepted estimate for %s", class)
		}
	}
	for _, tc := range []struct {
		indexer CDBIndexer
		unit    RateUnit
		method  ValuationMethod
		rate    Rate
		valid   bool
	}{
		{IndexerCDIPercent, RateUnitPercentCDI, ValuationESTIMATIVA, "110", true},
		{IndexerCDIPercent, RateUnitPercentCDI, ValuationMANUAL, "110", true},
		{IndexerPrefixadoAnual, RateUnitAnnualPercent, ValuationMANUAL, "12", true},
		{IndexerIPCAPlus, RateUnitAnnualSpreadPercent, ValuationMANUAL, "6", true},
		{IndexerOutroManual, "PERCENT_CUSTOM", ValuationMANUAL, "3.25", true},
		{IndexerPrefixadoAnual, RateUnitAnnualPercent, ValuationESTIMATIVA, "12", false},
		{IndexerIPCAPlus, RateUnitAnnualSpreadPercent, ValuationESTIMATIVA, "6", false},
	} {
		t.Run(string(tc.indexer)+"/"+string(tc.method), func(t *testing.T) {
			c := Contract{Kind: AssetCDB, Issuer: "Issuer", ContractedOn: "2025-01-01", Maturity: "2030-01-01", Indexer: tc.indexer, Rate: tc.rate, RateUnit: tc.unit, Convention: "manual contract terms"}
			if tc.indexer == IndexerOutroManual {
				c.CustomIndexer = "Custom"
			}
			i := Investment{Code: "CDB1", Asset: Asset{Class: AssetCDB, Name: "CDB", Currency: BRL}, CategoryID: 1, Method: tc.method, Contract: &c}
			got := i.Validate() == nil
			if got != tc.valid {
				t.Fatalf("valid=%v want %v", got, tc.valid)
			}
		})
	}
}

func TestAssetNormalizationAndValidation(t *testing.T) {
	if NormalizeMarket(" \t nyse \n") != "NYSE" || NormalizeCode("  Ab-1\t") != "Ab-1" || NormalizeIdentifierValue(" xYz ") != "xYz" {
		t.Fatal("normalization contract changed")
	}
	for _, cnpj := range []string{"11222333000181", "11111111111111", "123"} {
		if validCNPJ(cnpj) != (cnpj == "11222333000181") {
			t.Fatalf("CNPJ validation %q", cnpj)
		}
	}
	good := Asset{Class: AssetSTOCK, Name: "foreign", Currency: USD, LocationCountry: "US"}
	if good.Validate() != nil {
		t.Fatal("manual foreign stock rejected")
	}
	good.Exchange = "NYSE"
	if good.Validate() == nil {
		t.Fatal("partial market identity accepted")
	}
	good.Exchange, good.Symbol = "NYSE", "ABC"
	good.LocationCountry = "ZZ"
	if good.Validate() == nil {
		t.Fatal("non-ISO country accepted")
	}
}
