package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type investments struct{ db *sql.DB }

var _ app.InvestmentRepository = (*investments)(nil)

func (s *Store) Investments() app.InvestmentRepository { return &investments{db: s.db} }

func (r *investments) Create(ctx context.Context, candidate domain.Investment) (domain.Investment, error) {
	candidate.Code = domain.NormalizeCode(candidate.Code)
	candidate.Asset.Class = domain.AssetClass(domain.NormalizeMarket(string(candidate.Asset.Class)))
	candidate.Asset.Exchange = normalizeOptional(candidate.Asset.Exchange)
	candidate.Asset.Symbol = normalizeOptional(candidate.Asset.Symbol)
	candidate.Asset.Currency = domain.Currency(domain.NormalizeMarket(string(candidate.Asset.Currency)))
	if candidate.Validate() != nil || candidate.ID != 0 || candidate.Asset.ID != 0 {
		return domain.Investment{}, domain.ErrInvalidAsset
	}
	if candidate.State == "" {
		candidate.State = domain.InvestmentOpen
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	defer tx.Rollback()
	confirmed, err := checkDraftConfirmation(ctx, tx, "investment", strings.TrimPrefix(candidate.Code, "investment-"))
	if err != nil {
		return domain.Investment{}, err
	}
	old, findErr := findInvestmentByCode(ctx, tx, candidate.Code)
	if findErr == nil {
		matches, err := sameCreationFacts(ctx, tx, old, candidate)
		if err != nil {
			return domain.Investment{}, err
		}
		if !matches {
			return domain.Investment{}, app.ErrConflict
		}
		if err = appendIdentifiers(ctx, tx, old.Asset.ID, candidate.Asset.Identifiers); err != nil {
			return domain.Investment{}, storageError(err)
		}
		if err = recordDraftConfirmation(ctx, tx, confirmed, old.ID); err != nil {
			return domain.Investment{}, err
		}
		if err = tx.Commit(); err != nil {
			return domain.Investment{}, storageError(err)
		}
		return old, nil
	}
	if !errors.Is(findErr, app.ErrNotFound) {
		return domain.Investment{}, findErr
	}
	if candidate.Contract != nil && candidate.Contract.Indexer == domain.IndexerOutroManual && candidate.Contract.RateUnit != "" && candidate.Contract.RateUnit != domain.RateUnitAnnualPercent && candidate.Contract.RateUnit != domain.RateUnitAnnualSpreadPercent {
		return domain.Investment{}, app.ErrInvalidInvestment
	}
	var archived bool
	if err = tx.QueryRowContext(ctx, "SELECT archived FROM categories WHERE id=?", candidate.CategoryID).Scan(&archived); err != nil {
		return domain.Investment{}, storageError(err)
	}
	if archived {
		return domain.Investment{}, app.ErrArchivedCategory
	}
	if candidate.Asset.Class != domain.AssetCDB {
		oldAsset, findErr := findCanonicalAsset(ctx, tx, candidate.Asset)
		if findErr == nil {
			old, investErr := findInvestmentByAsset(ctx, tx, oldAsset.ID)
			if investErr == nil {
				matches, err := sameCreationFacts(ctx, tx, old, candidate)
				if err != nil {
					return domain.Investment{}, err
				}
				if !matches {
					return domain.Investment{}, app.ErrConflict
				}
				if err = appendIdentifiers(ctx, tx, old.Asset.ID, candidate.Asset.Identifiers); err != nil {
					return domain.Investment{}, storageError(err)
				}
				if err = recordDraftConfirmation(ctx, tx, confirmed, old.ID); err != nil {
					return domain.Investment{}, err
				}
				if err = tx.Commit(); err != nil {
					return domain.Investment{}, storageError(err)
				}
				return old, nil
			}
			if !errors.Is(investErr, app.ErrNotFound) {
				return domain.Investment{}, investErr
			}
		} else if !errors.Is(findErr, app.ErrNotFound) {
			return domain.Investment{}, findErr
		}
	}
	assetID, err := insertAsset(ctx, tx, candidate.Asset)
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	if err = appendIdentifiers(ctx, tx, assetID, candidate.Asset.Identifiers); err != nil {
		return domain.Investment{}, storageError(err)
	}
	investmentID, err := nextID(ctx, tx, "investments")
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	contractID := int64(0)
	partialTerms := candidate.Contract != nil && candidate.Contract.Kind == domain.AssetCDB && candidate.Contract.Validate(domain.AssetCDB) != nil
	if candidate.Contract != nil && !partialTerms {
		contractID, err = nextID(ctx, tx, "contracts")
		if err != nil {
			return domain.Investment{}, storageError(err)
		}
	}
	var contractValue any
	if contractID != 0 {
		contractValue = contractID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES (?,?,?,?,?,?,?)`, investmentID, candidate.Code, assetID, candidate.CategoryID, string(candidate.State), string(candidate.Method), contractValue)
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	if partialTerms {
		c := candidate.Contract
		_, err = tx.ExecContext(ctx, `INSERT INTO manual_cdb_terms(investment_id,issuer,contracted_on,maturity,indexer,rate_input_text,rate_unit,convention,custom_indexer) VALUES (?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''))`, investmentID, c.Issuer, string(c.ContractedOn), string(c.Maturity), string(c.Indexer), string(c.Rate), string(c.RateUnit), c.Convention, c.CustomIndexer)
		if err != nil {
			return domain.Investment{}, storageError(err)
		}
	} else if candidate.Contract != nil {
		if err = insertContract(ctx, tx, contractID, investmentID, assetID, *candidate.Contract); err != nil {
			return domain.Investment{}, storageError(err)
		}
	}
	if err = recordDraftConfirmation(ctx, tx, confirmed, investmentID); err != nil {
		return domain.Investment{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Investment{}, storageError(err)
	}
	return r.Get(ctx, investmentID)
}

func normalizeOptional(s string) string {
	if s == "" {
		return ""
	}
	return domain.NormalizeMarket(s)
}
func nextID(ctx context.Context, tx *sql.Tx, table string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(id),0)+1 FROM "+table).Scan(&id)
	return id, err
}
func insertAsset(ctx context.Context, tx *sql.Tx, a domain.Asset) (int64, error) {
	var location, issuer, exchange, symbol, cnpj, treasuryType, treasuryDate any
	if a.LocationCountry != "" {
		location = a.LocationCountry
	}
	if a.IssuerCountry != "" {
		issuer = a.IssuerCountry
	}
	if a.Exchange != "" {
		exchange = a.Exchange
	}
	if a.Symbol != "" {
		symbol = a.Symbol
	}
	if a.CNPJ != "" {
		cnpj = a.CNPJ
	}
	if a.TreasuryType != "" {
		treasuryType = domain.NormalizeMarket(a.TreasuryType)
	}
	if a.TreasuryMaturity != "" {
		treasuryDate = string(a.TreasuryMaturity)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO assets(asset_class,name,currency,location_country,issuer_country,exchange,symbol,cnpj,treasury_type,treasury_maturity) VALUES (?,?,?,?,?,?,?,?,?,?)`, string(a.Class), a.Name, string(a.Currency), location, issuer, exchange, symbol, cnpj, treasuryType, treasuryDate)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}
func appendIdentifiers(ctx context.Context, tx *sql.Tx, assetID int64, ids []domain.ExternalIdentifier) error {
	for _, id := range ids {
		scheme := domain.NormalizeIdentifierScheme(id.Scheme)
		value := domain.NormalizeIdentifierValue(id.Value)
		var oldAsset int64
		err := tx.QueryRowContext(ctx, "SELECT asset_id FROM asset_identifiers WHERE scheme_key=? AND value_key=?", scheme, value).Scan(&oldAsset)
		if err == nil {
			if oldAsset != assetID {
				return app.ErrConflict
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO asset_identifiers(asset_id,scheme,value) VALUES (?,?,?)", assetID, scheme, value); err != nil {
			return err
		}
	}
	return nil
}
func findCanonicalAsset(ctx context.Context, tx *sql.Tx, a domain.Asset) (domain.Asset, error) {
	var id int64
	var err error
	if a.Class == domain.AssetTESOURO {
		err = tx.QueryRowContext(ctx, `SELECT id FROM assets WHERE asset_class_key=? AND treasury_type_key=? AND treasury_maturity=? AND currency_key=?`, string(a.Class), domain.NormalizeMarket(a.TreasuryType), string(a.TreasuryMaturity), string(a.Currency)).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT id FROM assets WHERE asset_class_key=? AND exchange_key=? AND symbol_key=? AND currency_key=?`, string(a.Class), domain.NormalizeMarket(a.Exchange), domain.NormalizeMarket(a.Symbol), string(a.Currency)).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Asset{}, app.ErrNotFound
	}
	if err != nil {
		return domain.Asset{}, storageError(err)
	}
	return loadAsset(ctx, tx, id)
}
func findInvestmentByCode(ctx context.Context, tx *sql.Tx, code string) (domain.Investment, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM investments WHERE investment_code_key=?", domain.NormalizeCode(code)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Investment{}, app.ErrNotFound
	}
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	return loadInvestment(ctx, tx, id)
}
func findInvestmentByAsset(ctx context.Context, tx *sql.Tx, assetID int64) (domain.Investment, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM investments WHERE asset_id=?", assetID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Investment{}, app.ErrNotFound
	}
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	return loadInvestment(ctx, tx, id)
}
func sameAssetFacts(a, b domain.Asset) bool {
	return a.Class == b.Class && a.Name == b.Name && a.Currency == b.Currency && a.LocationCountry == b.LocationCountry && a.IssuerCountry == b.IssuerCountry && a.CNPJ == b.CNPJ && a.Exchange == b.Exchange && a.Symbol == b.Symbol && domain.NormalizeMarket(a.TreasuryType) == domain.NormalizeMarket(b.TreasuryType) && a.TreasuryMaturity == b.TreasuryMaturity
}
func sameContract(a, b *domain.Contract) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Kind != b.Kind || a.Issuer != b.Issuer || a.ContractedOn != b.ContractedOn || a.Maturity != b.Maturity || a.Indexer != b.Indexer || a.RateUnit != b.RateUnit || a.Convention != b.Convention || a.CustomIndexer != b.CustomIndexer || domain.NormalizeMarket(a.TreasuryType) != domain.NormalizeMarket(b.TreasuryType) {
		return false
	}
	x, e1 := domain.ParseDecimal(string(a.Rate))
	y, e2 := domain.ParseDecimal(string(b.Rate))
	if e1 != nil || e2 != nil {
		return a.Rate == b.Rate
	}
	cmp, err := x.Cmp(y)
	return err == nil && cmp == 0
}
func sameIdentifiers(a, b []domain.ExternalIdentifier) bool {
	keys := func(ids []domain.ExternalIdentifier) map[domain.ExternalIdentifier]bool {
		result := make(map[domain.ExternalIdentifier]bool, len(ids))
		for _, id := range ids {
			result[domain.ExternalIdentifier{Scheme: domain.NormalizeIdentifierScheme(id.Scheme), Value: domain.NormalizeIdentifierValue(id.Value)}] = true
		}
		return result
	}
	left, right := keys(a), keys(b)
	if len(left) != len(right) {
		return false
	}
	for id := range left {
		if !right[id] {
			return false
		}
	}
	return true
}

func sameCreationFacts(ctx context.Context, tx *sql.Tx, old, candidate domain.Investment) (bool, error) {
	var original sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT category_id FROM investment_creation_categories WHERE investment_id=?`, old.ID).Scan(&original)
	if err != nil {
		return false, storageError(err)
	}
	if !original.Valid {
		err = tx.QueryRowContext(ctx, `SELECT category_id FROM creation_category_revisions WHERE investment_id=? ORDER BY version DESC LIMIT 1`, old.ID).Scan(&original)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(ctx, `SELECT category_id FROM investment_creation_category_reconciliations WHERE investment_id=?`, old.ID).Scan(&original)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, storageError(err)
		}
	}
	if !original.Valid {
		old.CategoryID = candidate.CategoryID
		if sameInvestmentFacts(old, candidate) {
			return false, app.ErrUnknownCreationCategory
		}
		return false, nil
	}
	old.CategoryID = original.Int64
	return sameInvestmentFacts(old, candidate), nil
}

func sameInvestmentFacts(old, candidate domain.Investment) bool {
	return old.Code == candidate.Code && old.CategoryID == candidate.CategoryID && old.State == candidate.State && old.Method == candidate.Method && sameAssetFacts(old.Asset, candidate.Asset) && sameIdentifiers(old.Asset.Identifiers, candidate.Asset.Identifiers) && sameContract(old.Contract, candidate.Contract)
}

func insertContract(ctx context.Context, tx *sql.Tx, id, investmentID, assetID int64, c domain.Contract) error {
	var issuer, contracted, indexer, rateValue, rateInput, unit, convention, custom, treasury any
	maturity := string(c.Maturity)
	if c.Kind == domain.AssetCDB {
		issuer = c.Issuer
		contracted = string(c.ContractedOn)
		indexer = string(c.Indexer)
		rateInput = string(c.Rate)
		rateValue = canonicalDecimal(string(c.Rate))
		unit = string(c.RateUnit)
		convention = c.Convention
		if c.CustomIndexer != "" {
			custom = c.CustomIndexer
		}
	} else {
		treasury = domain.NormalizeMarket(c.TreasuryType)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO contracts(id,investment_id,asset_id,contract_kind,issuer,contracted_on,maturity,indexer,rate_value,rate_input_text,rate_unit,convention,custom_indexer,treasury_type) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, investmentID, assetID, string(c.Kind), issuer, contracted, maturity, indexer, rateValue, rateInput, unit, convention, custom, treasury)
	return err
}
func canonicalDecimal(value string) string {
	left, right, ok := strings.Cut(value, ".")
	if !ok {
		left = strings.TrimLeft(left, "0")
		if left == "" {
			return "0"
		}
		return left
	}
	left = strings.TrimLeft(left, "0")
	if left == "" {
		left = "0"
	}
	right = strings.TrimRight(right, "0")
	if right == "" {
		return left
	}
	return left + "." + right
}

type assetQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func loadAsset(ctx context.Context, q assetQueryer, id int64) (domain.Asset, error) {
	var a domain.Asset
	var location, issuer, exchange, symbol, cnpj, tt, tm sql.NullString
	err := q.QueryRowContext(ctx, `SELECT id,asset_class,name,currency,location_country,issuer_country,exchange,symbol,cnpj,treasury_type,treasury_maturity FROM assets WHERE id=?`, id).Scan(&a.ID, &a.Class, &a.Name, &a.Currency, &location, &issuer, &exchange, &symbol, &cnpj, &tt, &tm)
	if err != nil {
		return domain.Asset{}, storageError(err)
	}
	a.LocationCountry = location.String
	a.IssuerCountry = issuer.String
	a.Exchange = exchange.String
	a.Symbol = symbol.String
	a.CNPJ = cnpj.String
	a.TreasuryType = tt.String
	a.TreasuryMaturity = domain.CivilDate(tm.String)
	rows, err := q.QueryContext(ctx, "SELECT scheme,value FROM asset_identifiers WHERE asset_id=? ORDER BY id", id)
	if err != nil {
		return domain.Asset{}, storageError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var v domain.ExternalIdentifier
		if err = rows.Scan(&v.Scheme, &v.Value); err != nil {
			return domain.Asset{}, storageError(err)
		}
		a.Identifiers = append(a.Identifiers, v)
	}
	if err = rows.Err(); err != nil {
		return domain.Asset{}, storageError(err)
	}
	return a, nil
}
func loadInvestment(ctx context.Context, tx assetQueryer, id int64) (domain.Investment, error) {
	var i domain.Investment
	var assetID int64
	var contractID sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT id,investment_code,asset_id,category_id,state,valuation_method,contract_id FROM investments WHERE id=?`, id).Scan(&i.ID, &i.Code, &assetID, &i.CategoryID, &i.State, &i.Method, &contractID)
	if err != nil {
		return domain.Investment{}, storageError(err)
	}
	i.Asset, err = loadAsset(ctx, tx, assetID)
	if err != nil {
		return domain.Investment{}, err
	}
	if contractID.Valid {
		c, err := loadContract(ctx, tx, contractID.Int64)
		if err != nil {
			return domain.Investment{}, err
		}
		i.Contract = &c
	} else if i.Asset.Class == domain.AssetCDB {
		var issuer, contracted, maturity, indexer, rate, unit, convention, custom sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT issuer,contracted_on,maturity,indexer,rate_input_text,rate_unit,convention,custom_indexer FROM manual_cdb_terms WHERE investment_id=?`, id).Scan(&issuer, &contracted, &maturity, &indexer, &rate, &unit, &convention, &custom)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return domain.Investment{}, storageError(err)
		}
		if err == nil {
			i.Contract = &domain.Contract{Kind: domain.AssetCDB, Issuer: issuer.String, ContractedOn: domain.CivilDate(contracted.String), Maturity: domain.CivilDate(maturity.String), Indexer: domain.CDBIndexer(indexer.String), Rate: domain.Rate(rate.String), RateUnit: domain.RateUnit(unit.String), Convention: convention.String, CustomIndexer: custom.String}
		}
	}
	return i, nil
}
func loadContract(ctx context.Context, tx assetQueryer, id int64) (domain.Contract, error) {
	var c domain.Contract
	var issuer, contracted, indexer, rateValue, rateInput, unit, convention, custom, tt sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT id,contract_kind,issuer,contracted_on,maturity,indexer,rate_value,rate_input_text,rate_unit,convention,custom_indexer,treasury_type FROM contracts WHERE id=?`, id).Scan(&c.ID, &c.Kind, &issuer, &contracted, &c.Maturity, &indexer, &rateValue, &rateInput, &unit, &convention, &custom, &tt)
	if err != nil {
		return domain.Contract{}, storageError(err)
	}
	c.Issuer = issuer.String
	c.ContractedOn = domain.CivilDate(contracted.String)
	c.Indexer = domain.CDBIndexer(indexer.String)
	c.Rate = domain.Rate(rateInput.String)
	c.RateUnit = domain.RateUnit(unit.String)
	c.Convention = convention.String
	c.CustomIndexer = custom.String
	c.TreasuryType = tt.String
	_ = rateValue
	return c, nil
}
func (r *investments) Get(ctx context.Context, id int64) (domain.Investment, error) {
	if id <= 0 {
		return domain.Investment{}, app.ErrNotFound
	}
	return loadInvestment(ctx, r.db, id)
}
func (r *investments) List(ctx context.Context) ([]domain.Investment, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id FROM investments ORDER BY id")
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, storageError(err)
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, storageError(err)
	}
	result := make([]domain.Investment, 0, len(ids))
	for _, id := range ids {
		v, e := loadInvestment(ctx, r.db, id)
		if e != nil {
			return nil, e
		}
		result = append(result, v)
	}
	return result, nil
}
func (r *investments) ChangeCategory(ctx context.Context, id, categoryID int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM investments WHERE id=?)", id).Scan(&exists); err != nil {
		return storageError(err)
	}
	if !exists {
		return app.ErrNotFound
	}
	var archived bool
	if err = tx.QueryRowContext(ctx, "SELECT archived FROM categories WHERE id=?", categoryID).Scan(&archived); err != nil {
		return storageError(err)
	}
	if archived {
		return app.ErrArchivedCategory
	}
	if _, err = tx.ExecContext(ctx, "UPDATE investments SET category_id=? WHERE id=?", categoryID, id); err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}
func (r *investments) String() string { return fmt.Sprintf("investments(%p)", r.db) }
