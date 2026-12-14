package localhttp

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/gleison/peculi/internal/domain"
	"github.com/gleison/peculi/web"
)

func TestInvestmentFormRejectsIncompatibleContractAndPartialIdentifier(t *testing.T) {
	for _, class := range []string{"ACAO", "FII", "ETF", "STOCK", "REIT", "TESOURO", "OUTROS"} {
		form := web.InvestmentFormView{Code: "code", Class: class, Name: "Name", Currency: "BRL", CategoryID: "1", Method: "MANUAL", Issuer: "Banco", IdentifierScheme: "ISIN"}
		_, errors := investmentFromForm(form)
		if errors["contract"] == "" || errors["identifier_value"] == "" {
			t.Fatalf("%s: missing errors: %#v", class, errors)
		}
	}
}

func TestInvestmentFormReportsCNPJAndContractChronology(t *testing.T) {
	form := web.InvestmentFormView{Code: "x", Class: "CDB", Name: "CDB", Currency: "BRL", CategoryID: "1", Method: "MANUAL", CNPJ: "123", Issuer: "Banco", ContractedOn: "2030-01-01", Maturity: "2029-01-01", Indexer: "CDI_PERCENT", Rate: "100", RateUnit: "PERCENT_OF_CDI", Convention: "CDI"}
	_, validation := investmentFromForm(form)
	if validation["cnpj"] == "" || validation["maturity"] == "" || validation["contract"] == "" || validation["class"] != "" {
		t.Fatalf("unexpected validation errors: %#v", validation)
	}
}

func TestMovementFormRetainsTaxWithheldAndOptionalDates(t *testing.T) {
	values := url.Values{
		"source": {"manual"}, "external_id": {"trade-1"}, "type": {"COMPRA"},
		"date": {"2025-01-02"}, "order": {"1"}, "quantity": {"1.5"},
		"unit_price": {"100"}, "gross": {"150"}, "currency": {"BRL"},
		"fees": {"2.50"}, "tax_withheld": {"1.25"},
		"negotiation_date": {"2025-01-02"}, "settlement_date": {"2025-01-03"},
		"notes": {"retenção conhecida"},
	}
	movement, message := movementFromForm(values, 9)
	if message != "" {
		t.Fatal(message)
	}
	if movement.TaxWithheld == nil || *movement.TaxWithheld != domain.Money("1.25") || movement.Fees == nil || *movement.Fees != domain.Money("2.50") {
		t.Fatalf("optional monetary fields lost: %#v", movement)
	}
	if movement.NegotiationDate == nil || movement.SettlementDate == nil || string(*movement.SettlementDate) != "2025-01-03" {
		t.Fatalf("optional dates lost: %#v", movement)
	}
}

func TestInvestmentFormCompatibilityMatrix(t *testing.T) {
	valid := []struct {
		class    string
		method   string
		exchange string
		symbol   string
		contract *domain.Contract
	}{
		{"ACAO", "MANUAL", "", "", nil},
		{"FII", "MANUAL", "", "", nil},
		{"ETF", "MANUAL", "", "", nil},
		{"STOCK", "MANUAL", "", "", nil},
		{"REIT", "MANUAL", "", "", nil},
		{"ACAO", "COTACAO", "B3", "ABCD3", nil},
		{"TESOURO", "MANUAL", "", "", &domain.Contract{Kind: domain.AssetTESOURO, TreasuryType: "Tesouro IPCA+", Maturity: "2035-05-15"}},
		{"CDB", "MANUAL", "", "", &domain.Contract{Kind: domain.AssetCDB, Issuer: "Banco", ContractedOn: "2026-01-01", Maturity: "2030-01-01", Indexer: domain.IndexerPrefixadoAnual, Rate: "12", RateUnit: domain.RateUnitAnnualPercent, Convention: "12% ao ano"}},
		{"CDB", "MANUAL", "", "", &domain.Contract{Kind: domain.AssetCDB, Issuer: "Banco", ContractedOn: "2026-01-01", Maturity: "2030-01-01", Indexer: domain.IndexerIPCAPlus, Rate: "6", RateUnit: domain.RateUnitAnnualSpreadPercent, Convention: "IPCA + 6% a.a."}},
		{"CDB", "MANUAL", "", "", &domain.Contract{Kind: domain.AssetCDB, Issuer: "Banco", ContractedOn: "2026-01-01", Maturity: "2030-01-01", Indexer: domain.IndexerOutroManual, Rate: "1.2345", RateUnit: domain.RateUnitAnnualPercent, Convention: "Taxa acordada em contrato", CustomIndexer: "Índice local XYZ"}},
		{"OUTROS", "MANUAL", "", "", nil},
	}
	for index, tc := range valid {
		t.Run(tc.class+"-"+tc.method+"-"+strconvFormat(int64(index)), func(t *testing.T) {
			asset := domain.Asset{Class: domain.AssetClass(tc.class), Name: "Instrumento", Currency: domain.BRL, Exchange: tc.exchange, Symbol: tc.symbol}
			if tc.class == "TESOURO" {
				asset.TreasuryType = tc.contract.TreasuryType
				asset.TreasuryMaturity = tc.contract.Maturity
			}
			investment := domain.Investment{Code: "stable-code", Asset: asset, CategoryID: 1, Method: domain.ValuationMethod(tc.method), Contract: tc.contract}
			if err := investment.Validate(); err != nil {
				t.Fatalf("approved class/method rejected: %v", err)
			}
		})
	}
	invalid := []domain.Investment{
		{Code: "bad", Asset: domain.Asset{Class: domain.AssetSTOCK, Name: "Foreign", Currency: domain.USD}, CategoryID: 1, Method: domain.ValuationCOTACAO},
		{Code: "bad", Asset: domain.Asset{Class: domain.AssetREIT, Name: "Foreign", Currency: domain.USD}, CategoryID: 1, Method: domain.ValuationESTIMATIVA},
		{Code: "bad", Asset: domain.Asset{Class: domain.AssetCDB, Name: "CDB", Currency: domain.BRL}, CategoryID: 1, Method: domain.ValuationESTIMATIVA, Contract: &domain.Contract{Kind: domain.AssetCDB, Issuer: "Banco", ContractedOn: "2026-01-01", Maturity: "2030-01-01", Indexer: domain.IndexerPrefixadoAnual, Rate: "12", RateUnit: domain.RateUnitAnnualPercent, Convention: "12% a.a."}},
		{Code: "bad", Asset: domain.Asset{Class: domain.AssetOUTROS, Name: "Other", Currency: domain.BRL}, CategoryID: 1, Method: domain.ValuationCOTACAO},
	}
	for _, item := range invalid {
		if item.Validate() == nil {
			t.Errorf("incompatible method accepted: %#v", item)
		}
	}
}

func TestInvestmentFormRetainsSubmittedValuesExactly(t *testing.T) {
	form := web.InvestmentFormView{Code: "code & <x>", Class: "ETF", Name: "A < B & C", Currency: "USD", LocationCountry: "US", IssuerCountry: "IE", Exchange: "NASDAQ", Symbol: "AB&CD", IdentifierScheme: "CUSIP", IdentifierValue: " id < 9 ", Method: "MANUAL", CategoryID: "4", Convention: "110% CDI & sem cálculo", CustomIndexer: "Index <custom>"}
	encoded := url.Values{"code": {form.Code}, "class": {form.Class}, "name": {form.Name}, "currency": {form.Currency}, "location_country": {form.LocationCountry}, "issuer_country": {form.IssuerCountry}, "exchange": {form.Exchange}, "symbol": {form.Symbol}, "identifier_scheme": {form.IdentifierScheme}, "identifier_value": {form.IdentifierValue}, "method": {form.Method}, "category_id": {form.CategoryID}, "convention": {form.Convention}, "custom_indexer": {form.CustomIndexer}}
	parsed, err := url.ParseQuery(encoded.Encode())
	if err != nil {
		t.Fatal(err)
	}
	got := web.InvestmentFormView{Code: parsed.Get("code"), Class: parsed.Get("class"), Name: parsed.Get("name"), Currency: parsed.Get("currency"), LocationCountry: parsed.Get("location_country"), IssuerCountry: parsed.Get("issuer_country"), Exchange: parsed.Get("exchange"), Symbol: parsed.Get("symbol"), IdentifierScheme: parsed.Get("identifier_scheme"), IdentifierValue: parsed.Get("identifier_value"), Method: parsed.Get("method"), CategoryID: parsed.Get("category_id"), Convention: parsed.Get("convention"), CustomIndexer: parsed.Get("custom_indexer")}
	if !reflect.DeepEqual(got, form) {
		t.Fatalf("form fields changed in round trip: %#v != %#v", got, form)
	}
}
