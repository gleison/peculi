package domain

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalidCategory = errors.New("invalid category")
var ErrInvalidGoal = errors.New("invalid goal")

// Money and CivilDate contain canonical text, not binary floats or instants.
// Their zero values are invalid; absence is represented by an optional Goal/date.
type Money string
type CivilDate string

type Currency string

const (
	BRL Currency = "BRL"
	USD Currency = "USD"
)

var moneyPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})(\.[0-9]{1,2})?$`)
var datePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func ParseMoney(text string) (Money, error) {
	if !moneyPattern.MatchString(text) {
		return "", ErrInvalidGoal
	}
	return Money(text), nil
}

func ParseCivilDate(text string) (CivilDate, error) {
	if !datePattern.MatchString(text) || text[:4] == "0000" {
		return "", ErrInvalidGoal
	}
	if _, err := time.Parse("2006-01-02", text); err != nil {
		return "", ErrInvalidGoal
	}
	return CivilDate(text), nil
}

type Goal struct {
	Total      Money
	Currency   Currency
	TargetDate *CivilDate
}

func (g Goal) Validate() error {
	if _, err := ParseMoney(string(g.Total)); err != nil {
		return ErrInvalidGoal
	}
	if strings.Trim(string(g.Total), "0.") == "" || (g.Currency != BRL && g.Currency != USD) {
		return ErrInvalidGoal
	}
	if g.TargetDate != nil {
		if _, err := ParseCivilDate(string(*g.TargetDate)); err != nil {
			return ErrInvalidGoal
		}
	}
	return nil
}

type Category struct {
	ID       int64
	Code     string
	Name     string
	Archived bool
	Goal     *Goal
}

func (c Category) Validate() error {
	if !utf8.ValidString(c.Code) || strings.TrimSpace(c.Code) == "" || strings.ContainsRune(c.Code, 0) || !utf8.ValidString(c.Name) || strings.TrimSpace(c.Name) == "" || strings.ContainsRune(c.Name, 0) {
		return ErrInvalidCategory
	}
	if c.Goal != nil {
		return c.Goal.Validate()
	}
	return nil
}
