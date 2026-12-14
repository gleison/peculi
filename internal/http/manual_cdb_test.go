package localhttp

import (
	"testing"

	"github.com/gleison/peculi/web"
)

func TestManualCDBFormUnknownConditions(t *testing.T) {
	form := web.InvestmentFormView{Code: "unknown", Class: "CDB", Name: "CDB", Currency: "BRL", CategoryID: "1", Method: "MANUAL"}
	investment, validation := investmentFromForm(form)
	if len(validation) != 0 || investment.Contract != nil {
		t.Fatalf("unknown: %+v %#v", investment, validation)
	}
	form.Issuer = "Bank"
	if partial, validation := investmentFromForm(form); len(validation) != 0 || partial.Contract == nil || partial.Contract.Issuer != "Bank" {
		t.Fatalf("partial rejected: %+v %#v", partial, validation)
	}
	form.Issuer = ""
	form.Method = "ESTIMATIVA"
	if _, validation := investmentFromForm(form); len(validation) == 0 {
		t.Fatal("estimate without conditions accepted")
	}
}
