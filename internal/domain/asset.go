package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

type AssetClass string
type ValuationMethod string
type CDBIndexer string
type RateUnit string

type InvestmentState string

const (
	AssetACAO    AssetClass = "ACAO"
	AssetFII     AssetClass = "FII"
	AssetETF     AssetClass = "ETF"
	AssetSTOCK   AssetClass = "STOCK"
	AssetREIT    AssetClass = "REIT"
	AssetTESOURO AssetClass = "TESOURO"
	AssetCDB     AssetClass = "CDB"
	AssetOUTROS  AssetClass = "OUTROS"

	ValuationCOTACAO    ValuationMethod = "COTACAO"
	ValuationESTIMATIVA ValuationMethod = "ESTIMATIVA"
	ValuationMANUAL     ValuationMethod = "MANUAL"

	IndexerCDIPercent     CDBIndexer = "CDI_PERCENT"
	IndexerPrefixadoAnual CDBIndexer = "PREFIXADO_ANUAL"
	IndexerIPCAPlus       CDBIndexer = "IPCA_PLUS"
	IndexerOutroManual    CDBIndexer = "OUTRO_MANUAL"

	RateUnitPercentCDI          RateUnit = "PERCENT_OF_CDI"
	RateUnitAnnualPercent       RateUnit = "ANNUAL_PERCENT"
	RateUnitAnnualSpreadPercent RateUnit = "ANNUAL_SPREAD_PERCENT"

	InvestmentOpen   InvestmentState = "ABERTO"
	InvestmentClosed InvestmentState = "ENCERRADO"
)

var (
	ErrInvalidAsset    = errors.New("invalid asset or investment")
	ErrInvalidContract = errors.New("invalid investment contract")
)

var cnpjPattern = regexp.MustCompile(`^[0-9]{14}$`)

// ExternalIdentifier is provenance only; it never merges assets.
type ExternalIdentifier struct{ Scheme, Value string }

type Asset struct {
	ID               int64
	Class            AssetClass
	Name             string
	Currency         Currency
	LocationCountry  string
	IssuerCountry    string
	Exchange         string
	Symbol           string
	CNPJ             string
	TreasuryType     string
	TreasuryMaturity CivilDate
	Identifiers      []ExternalIdentifier
}

type Contract struct {
	ID            int64
	Kind          AssetClass
	Issuer        string
	ContractedOn  CivilDate
	Maturity      CivilDate
	Indexer       CDBIndexer
	Rate          Rate
	RateUnit      RateUnit
	Convention    string
	CustomIndexer string
	TreasuryType  string
}

type Investment struct {
	ID         int64
	Code       string
	Asset      Asset
	CategoryID int64
	State      InvestmentState
	Method     ValuationMethod
	Contract   *Contract
}

func asciiTrim(s string) string { return strings.Trim(s, "\t\n\v\f\r ") }
func asciiUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}
func NormalizeMarket(s string) string           { return asciiUpper(asciiTrim(s)) }
func NormalizeCode(s string) string             { return asciiTrim(s) }
func NormalizeIdentifierScheme(s string) string { return asciiUpper(asciiTrim(s)) }
func NormalizeIdentifierValue(s string) string  { return asciiTrim(s) }

var iso3166Alpha2 = func() map[string]struct{} {
	codes := strings.Fields("AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW")
	result := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		result[code] = struct{}{}
	}
	return result
}()

func validCountry(s string) bool {
	if s == "" {
		return true
	}
	_, ok := iso3166Alpha2[s]
	return ok
}
func validText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && strings.TrimSpace(s) != ""
}
func validCNPJ(s string) bool {
	if !cnpjPattern.MatchString(s) {
		return false
	}
	allSame := true
	for i := 1; i < len(s); i++ {
		if s[i] != s[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	for _, pair := range [][2]int{{12, 5}, {13, 6}} {
		sum, weight := 0, pair[1]
		for i := 0; i < pair[0]; i++ {
			sum += int(s[i]-'0') * weight
			weight--
			if weight == 1 {
				weight = 9
			}
		}
		digit := sum % 11
		if digit < 2 {
			digit = 0
		} else {
			digit = 11 - digit
		}
		if int(s[pair[0]]-'0') != digit {
			return false
		}
	}
	return true
}

func (a Asset) Validate() error {
	if !validText(a.Name) || (a.Currency != BRL && a.Currency != USD) || !validCountry(a.LocationCountry) || !validCountry(a.IssuerCountry) {
		return ErrInvalidAsset
	}
	if a.CNPJ != "" && !validCNPJ(a.CNPJ) {
		return ErrInvalidAsset
	}
	if (a.Exchange == "") != (a.Symbol == "") {
		return ErrInvalidAsset
	}
	if a.Exchange != "" && (NormalizeMarket(a.Exchange) == "" || NormalizeMarket(a.Symbol) == "") {
		return ErrInvalidAsset
	}
	for _, id := range a.Identifiers {
		if NormalizeIdentifierScheme(id.Scheme) == "" || NormalizeIdentifierValue(id.Value) == "" || !utf8.ValidString(id.Value) || strings.ContainsRune(id.Value, 0) {
			return ErrInvalidAsset
		}
	}
	switch a.Class {
	case AssetACAO, AssetFII, AssetETF, AssetSTOCK, AssetREIT:
		if a.TreasuryType != "" || a.TreasuryMaturity != "" {
			return ErrInvalidAsset
		}
	case AssetTESOURO:
		if !validText(a.TreasuryType) || a.TreasuryMaturity == "" {
			return ErrInvalidAsset
		}
		if _, err := ParseCivilDate(string(a.TreasuryMaturity)); err != nil {
			return ErrInvalidAsset
		}
	case AssetCDB, AssetOUTROS:
		if a.Exchange != "" || a.TreasuryType != "" || a.TreasuryMaturity != "" {
			return ErrInvalidAsset
		}
	default:
		return ErrInvalidAsset
	}
	return nil
}

func (c Contract) Validate(class AssetClass) error {
	if class == AssetTESOURO {
		if c.Kind != AssetTESOURO || NormalizeMarket(c.TreasuryType) == "" || c.Maturity == "" {
			return ErrInvalidContract
		}
		if _, err := ParseCivilDate(string(c.Maturity)); err != nil {
			return ErrInvalidContract
		}
		return nil
	}
	if class != AssetCDB || c.Kind != AssetCDB || !validText(c.Issuer) || c.ContractedOn == "" || c.Maturity == "" || !validText(c.Convention) {
		return ErrInvalidContract
	}
	if _, err := ParseCivilDate(string(c.ContractedOn)); err != nil {
		return ErrInvalidContract
	}
	if _, err := ParseCivilDate(string(c.Maturity)); err != nil {
		return ErrInvalidContract
	}
	if c.Maturity < c.ContractedOn {
		return ErrInvalidContract
	}
	rate, err := ParseRate(string(c.Rate))
	if err != nil {
		return ErrInvalidContract
	}
	d, err := rate.Decimal()
	if err != nil || d.IsZero() {
		return ErrInvalidContract
	}
	switch c.Indexer {
	case IndexerCDIPercent:
		if c.RateUnit != RateUnitPercentCDI || c.CustomIndexer != "" {
			return ErrInvalidContract
		}
	case IndexerPrefixadoAnual:
		if c.RateUnit != RateUnitAnnualPercent || c.CustomIndexer != "" {
			return ErrInvalidContract
		}
	case IndexerIPCAPlus:
		if c.RateUnit != RateUnitAnnualSpreadPercent || c.CustomIndexer != "" {
			return ErrInvalidContract
		}
	case IndexerOutroManual:
		if c.RateUnit == "" || !validText(c.CustomIndexer) {
			return ErrInvalidContract
		}
	default:
		return ErrInvalidContract
	}
	return nil
}

// ValidatePartialCDB validates only supplied manual terms; empty strings mean unknown.
func (c Contract) ValidatePartialCDB() error {
	if c.Kind != AssetCDB || c.TreasuryType != "" {
		return ErrInvalidContract
	}
	for _, text := range []string{c.Issuer, c.Convention, c.CustomIndexer} {
		if text != "" && !validText(text) {
			return ErrInvalidContract
		}
	}
	for _, date := range []CivilDate{c.ContractedOn, c.Maturity} {
		if date != "" {
			if _, err := ParseCivilDate(string(date)); err != nil {
				return ErrInvalidContract
			}
		}
	}
	if c.Maturity != "" && c.ContractedOn != "" && c.Maturity < c.ContractedOn {
		return ErrInvalidContract
	}
	if c.Rate != "" {
		if _, err := ParseRate(string(c.Rate)); err != nil {
			return ErrInvalidContract
		}
	}
	switch c.Indexer {
	case "", IndexerCDIPercent, IndexerPrefixadoAnual, IndexerIPCAPlus, IndexerOutroManual:
	default:
		return ErrInvalidContract
	}
	switch c.RateUnit {
	case "", RateUnitPercentCDI, RateUnitAnnualPercent, RateUnitAnnualSpreadPercent:
	default:
		return ErrInvalidContract
	}
	if c.Indexer != "" && c.RateUnit != "" {
		if c.Indexer == IndexerCDIPercent && c.RateUnit != RateUnitPercentCDI || c.Indexer == IndexerPrefixadoAnual && c.RateUnit != RateUnitAnnualPercent || c.Indexer == IndexerIPCAPlus && c.RateUnit != RateUnitAnnualSpreadPercent || c.Indexer == IndexerOutroManual && c.RateUnit == RateUnitPercentCDI {
			return ErrInvalidContract
		}
	}
	if c.CustomIndexer != "" && c.Indexer != "" && c.Indexer != IndexerOutroManual {
		return ErrInvalidContract
	}
	return nil
}

func (i Investment) Validate() error {
	if NormalizeCode(i.Code) == "" || i.CategoryID <= 0 || i.Asset.Validate() != nil {
		return ErrInvalidAsset
	}
	if i.State == "" {
		i.State = InvestmentOpen
	}
	if i.State != InvestmentOpen && i.State != InvestmentClosed {
		return ErrInvalidAsset
	}
	if i.Method != ValuationCOTACAO && i.Method != ValuationESTIMATIVA && i.Method != ValuationMANUAL {
		return ErrInvalidAsset
	}
	validMethod := false
	switch i.Asset.Class {
	case AssetACAO, AssetFII, AssetETF, AssetSTOCK, AssetREIT:
		validMethod = i.Method == ValuationMANUAL || i.Method == ValuationCOTACAO && i.Asset.Exchange != "" && i.Asset.Symbol != ""
	case AssetTESOURO:
		validMethod = (i.Method == ValuationMANUAL || i.Method == ValuationCOTACAO) && i.Asset.TreasuryType != "" && i.Asset.TreasuryMaturity != ""
	case AssetCDB:
		validMethod = i.Method == ValuationMANUAL && (i.Contract == nil || i.Contract.Validate(AssetCDB) == nil || i.Contract.ValidatePartialCDB() == nil) || i.Method == ValuationESTIMATIVA && i.Contract != nil && i.Contract.Validate(AssetCDB) == nil && i.Contract.Indexer == IndexerCDIPercent
	case AssetOUTROS:
		validMethod = i.Method == ValuationMANUAL
	}
	if !validMethod {
		return ErrInvalidAsset
	}
	if i.Asset.Class == AssetTESOURO {
		if i.Contract == nil || i.Contract.Validate(AssetTESOURO) != nil || NormalizeMarket(i.Contract.TreasuryType) != NormalizeMarket(i.Asset.TreasuryType) || i.Contract.Maturity != i.Asset.TreasuryMaturity {
			return ErrInvalidContract
		}
	} else if i.Asset.Class != AssetCDB && i.Contract != nil {
		return ErrInvalidContract
	}
	return nil
}
