package domain

import "testing"

func TestCanonicalMoney(t *testing.T) {
	for _, text := range []string{"0", "0.0", "0.00", "0.01", "1", "1.0", "1.00", "10.20", "999999999999999.99"} {
		value, err := ParseMoney(text)
		if err != nil || string(value) != text {
			t.Errorf("round trip %q: %v", text, err)
		}
	}
	for _, text := range []string{"", "+1", "-1", "-0", " 1", "1 ", "1\n", "1e2", "1E2", "01", "00.10", ".1", "1.", "1.001", "1000000000000000", "1,00", "１", "NaN", "Inf", "1\x00"} {
		if _, err := ParseMoney(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestCivilDates(t *testing.T) {
	for _, text := range []string{"0001-01-01", "2024-02-29", "9999-12-31"} {
		if value, err := ParseCivilDate(text); err != nil || string(value) != text {
			t.Errorf("rejected %q", text)
		}
	}
	for _, text := range []string{"", "0000-01-01", "2025-02-29", "2024-04-31", "2024-13-01", "2024-00-01", "2024-01-00", "2024-1-01", " 2024-01-01", "2024-01-01T00:00:00Z"} {
		if _, err := ParseCivilDate(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestCategoryAndGoalValidation(t *testing.T) {
	if err := (Category{Code: "stable", Name: "Livre"}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, category := range []Category{{}, {Code: " ", Name: "Name"}, {Code: "code", Name: "\t"}, {Code: "code\x00", Name: "Name"}, {Code: "code", Name: string([]byte{0xff})}} {
		if err := category.Validate(); err == nil {
			t.Fatal("invalid category accepted")
		}
	}
	for _, zero := range []Money{"0", "0.0", "0.00"} {
		if err := (Goal{Total: zero, Currency: BRL}).Validate(); err == nil {
			t.Fatal("zero goal accepted")
		}
	}
	invalidDate := CivilDate("")
	for _, goal := range []Goal{{}, {Total: "1", Currency: "EUR"}, {Total: "1", Currency: USD, TargetDate: &invalidDate}} {
		if err := goal.Validate(); err == nil {
			t.Fatal("invalid goal accepted")
		}
	}
	if err := (Goal{Total: "0.01", Currency: USD}).Validate(); err != nil {
		t.Fatal(err)
	}
}
