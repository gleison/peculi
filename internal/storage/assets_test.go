package storage

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

func testInvestment(code string, categoryID int64) domain.Investment {
	return domain.Investment{Code: code, CategoryID: categoryID, State: domain.InvestmentOpen, Method: domain.ValuationCOTACAO, Asset: domain.Asset{Class: domain.AssetETF, Name: "ETF", Currency: domain.USD, LocationCountry: "US", IssuerCountry: "IE", Exchange: "NYSE", Symbol: "ABC", Identifiers: []domain.ExternalIdentifier{{Scheme: "CUSIP", Value: " 00Ab "}}}}
}
func testCDB(code string, categoryID int64, rate string) domain.Investment {
	c := domain.Contract{Kind: domain.AssetCDB, Issuer: "Bank", ContractedOn: "2025-01-01", Maturity: "2030-01-01", Indexer: domain.IndexerCDIPercent, Rate: domain.Rate(rate), RateUnit: domain.RateUnitPercentCDI, Convention: "terms exactly as recorded"}
	return domain.Investment{Code: code, CategoryID: categoryID, State: domain.InvestmentOpen, Method: domain.ValuationESTIMATIVA, Asset: domain.Asset{Class: domain.AssetCDB, Name: "CDB", Currency: domain.BRL, IssuerCountry: "BR"}, Contract: &c}
}
func newAssetCategory(t *testing.T, store *Store, code string) domain.Category {
	t.Helper()
	c, e := store.Categories().Create(context.Background(), domain.Category{Code: code, Name: code})
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestInvestmentRepositoryIdentityRetryAndCategoryChange(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "assets")
	second := newAssetCategory(t, store, "second")
	repo := store.Investments()
	ctx := context.Background()
	first, err := repo.Create(ctx, testInvestment("position", category.ID))
	if err != nil {
		t.Fatal(err)
	}
	alias := testInvestment("position", category.ID)
	alias.Asset.Exchange = " nyse "
	alias.Asset.Symbol = " abc "
	alias.Asset.Class = domain.AssetETF
	retried, err := repo.Create(ctx, alias)
	if err != nil || retried.ID != first.ID || retried.Asset.ID != first.Asset.ID {
		t.Fatalf("retry = %#v, %v", retried, err)
	}
	for name, identifiers := range map[string][]domain.ExternalIdentifier{
		"added": {{Scheme: "CUSIP", Value: "00Ab"}, {Scheme: "ISIN", Value: "US0000000001"}},
		"changed": {{Scheme: "CUSIP", Value: "different"}},
		"removed": nil,
	} {
		retry := testInvestment("position", category.ID)
		retry.Asset.Identifiers = identifiers
		if _, err = repo.Create(ctx, retry); !errors.Is(err, app.ErrConflict) {
			t.Errorf("%s identifier retry: %v", name, err)
		}
	}
	var identifierCount int
	if err = store.db.QueryRow("SELECT count(*) FROM asset_identifiers WHERE asset_id=?", first.Asset.ID).Scan(&identifierCount); err != nil || identifierCount != 1 {
		t.Fatalf("identifier retry count=%d err=%v", identifierCount, err)
	}
	conflict := testInvestment("position", second.ID)
	if _, err = repo.Create(ctx, conflict); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("category retry conflict=%v", err)
	}
	beforeAsset, beforeCode := first.Asset.ID, first.Code
	err = repo.ChangeCategory(ctx, first.ID, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, err := repo.Get(ctx, first.ID)
	if err != nil || after.CategoryID != second.ID || after.Asset.ID != beforeAsset || after.Code != beforeCode {
		t.Fatalf("category change mutated identity: %#v %v", after, err)
	}
	if err = store.Categories().Archive(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if err = repo.ChangeCategory(ctx, first.ID, second.ID); !errors.Is(err, app.ErrArchivedCategory) {
		t.Fatalf("archived category accepted: %v", err)
	}
}

func TestCDBCodeRetryUsesNumericRateAndDistinctCodesRemainSeparate(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "cdb")
	secondCategory := newAssetCategory(t, store, "cdb-other")
	repo := store.Investments()
	ctx := context.Background()
	first, err := repo.Create(ctx, testCDB("deposit-A", category.ID, "110.00"))
	if err != nil {
		t.Fatal(err)
	}
	retry := testCDB("deposit-A", category.ID, "110")
	got, err := repo.Create(ctx, retry)
	if err != nil || got.ID != first.ID || got.Contract.Rate != "110.00" {
		t.Fatalf("scale retry %#v %v", got, err)
	}
	second, err := repo.Create(ctx, testCDB("deposit-B", category.ID, "110"))
	if err != nil || second.ID == first.ID || second.Asset.ID == first.Asset.ID || second.Contract.ID == first.Contract.ID {
		t.Fatalf("distinct CDBs %#v %v", second, err)
	}
	if _, err = repo.Create(ctx, testCDB("deposit-A", category.ID, "111")); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed rate retry=%v", err)
	}
	changedCategory := testCDB("deposit-A", secondCategory.ID, "110.00")
	if _, err = repo.Create(ctx, changedCategory); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed category retry=%v", err)
	}
	changedTerms := testCDB("deposit-A", category.ID, "110.00")
	changedTerms.Contract.Convention = "different terms"
	if _, err = repo.Create(ctx, changedTerms); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("changed contract terms retry=%v", err)
	}
	if _, err = store.db.Exec("UPDATE contracts SET convention='changed' WHERE id=?", first.Contract.ID); err == nil {
		t.Fatal("contract terms update accepted")
	}
	if _, err = store.db.Exec("UPDATE investments SET contract_id=NULL WHERE id=?", first.ID); err == nil {
		t.Fatal("investment contract link update accepted")
	}
	var investments, assets, contracts int
	for table, dest := range map[string]*int{"investments": &investments, "assets": &assets, "contracts": &contracts} {
		if err = store.db.QueryRow("SELECT count(*) FROM " + table).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	if investments != 2 || assets != 2 || contracts != 2 {
		t.Fatalf("rows investments=%d assets=%d contracts=%d", investments, assets, contracts)
	}
}

func TestConcurrentIdentityRetriesSerialize(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "parallel")
	repo := store.Investments()
	const workers = 12
	ids := make(chan int64, workers)
	errs := make(chan error, workers)
	var group sync.WaitGroup
	for n := 0; n < workers; n++ {
		group.Add(1)
		go func() {
			defer group.Done()
			value, err := repo.Create(context.Background(), testCDB("same-code", category.ID, "110.00"))
			if err != nil {
				errs <- err
				return
			}
			ids <- value.ID
		}()
	}
	group.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent identical create: %v", err)
	}
	var canonical int64
	for id := range ids {
		if canonical == 0 {
			canonical = id
		} else if canonical != id {
			t.Fatalf("concurrent retries returned %d and %d", canonical, id)
		}
	}
	for n := 0; n < workers; n++ {
		group.Add(1)
		go func(rate string) {
			defer group.Done()
			_, err := repo.Create(context.Background(), testCDB("conflict-code", category.ID, rate))
			if err != nil && !errors.Is(err, app.ErrConflict) {
				errs <- err
			}
		}(map[bool]string{true: "110", false: "111"}[n%2 == 0])
	}
	group.Wait()
	var count int
	if err := store.db.QueryRow("SELECT count(*) FROM investments WHERE investment_code_key='conflict-code'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("conflicting retries rows=%d err=%v", count, err)
	}
}

func TestTreasuryIdentityNormalizesNameAndSeparatesMaturity(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "treasury")
	repo := store.Investments()
	ctx := context.Background()
	makeTreasury := func(code, name, maturity string) domain.Investment {
		return domain.Investment{Code: code, CategoryID: category.ID, State: domain.InvestmentOpen, Method: domain.ValuationMANUAL, Asset: domain.Asset{Class: domain.AssetTESOURO, Name: "Tesouro", Currency: domain.BRL, TreasuryType: name, TreasuryMaturity: domain.CivilDate(maturity)}, Contract: &domain.Contract{Kind: domain.AssetTESOURO, TreasuryType: name, Maturity: domain.CivilDate(maturity)}}
	}
	first, err := repo.Create(ctx, makeTreasury("NTN-1", " Tesouro IPCA+ ", "2035-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	retry, err := repo.Create(ctx, makeTreasury("NTN-1", "tesouro ipca+", "2035-01-01"))
	if err != nil || retry.ID != first.ID {
		t.Fatalf("Treasury normalized retry %#v %v", retry, err)
	}
	other, err := repo.Create(ctx, makeTreasury("NTN-2", "Tesouro IPCA+", "2036-01-01"))
	if err != nil || other.Asset.ID == first.Asset.ID || other.Contract.ID == first.Contract.ID {
		t.Fatalf("different maturity identity %#v %v", other, err)
	}
}

func TestAssetGeneratedKeysAndDirectSQLInvariants(t *testing.T) {
	store := openTestStore(t)
	category := newAssetCategory(t, store, "sql")
	var version string
	if err := store.db.QueryRow("SELECT sqlite_version()").Scan(&version); err != nil || !supportsGeneratedColumns(version) {
		t.Fatalf("SQLite version=%q err=%v", version, err)
	}
	t.Logf("SQLite runtime version: %s", version)
	execSQL(t, store.db, `INSERT INTO assets(asset_class,name,currency,exchange,symbol) VALUES('ETF','First','USD','NYSE','ABC')`)
	if _, err := store.db.Exec(`INSERT INTO assets(asset_class,name,currency,exchange,symbol) VALUES(' etf ','Alias',' usd ',' nyse ',' abc ')`); err == nil {
		t.Fatal("generated market alias bypassed unique key")
	}
	var classKey, exchangeKey, symbolKey, currencyKey string
	if err := store.db.QueryRow("SELECT asset_class_key,exchange_key,symbol_key,currency_key FROM assets").Scan(&classKey, &exchangeKey, &symbolKey, &currencyKey); err != nil || classKey != "ETF" || exchangeKey != "NYSE" || symbolKey != "ABC" || currencyKey != "USD" {
		t.Fatalf("generated keys %q %q %q %q %v", classKey, exchangeKey, symbolKey, currencyKey, err)
	}
	if _, err := store.db.Exec(`INSERT INTO assets(asset_class,name,currency,exchange,symbol) VALUES('ETF','Different market','USD','NASDAQ','ABC')`); err != nil {
		t.Fatalf("different market should be distinct: %v", err)
	}
	if _, err := store.db.Exec(`INSERT INTO assets(asset_class,name,currency,treasury_type,treasury_maturity) VALUES('TESOURO','Treasury','BRL',' Tesouro IPCA+ ','2035-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO assets(asset_class,name,currency,treasury_type,treasury_maturity) VALUES('TESOURO','Alias','BRL','tesouro ipca+','2035-01-01')`); err == nil {
		t.Fatal("Treasury normalized alias bypassed key")
	}
	if _, err := store.db.Exec(`INSERT INTO assets(asset_class,name,currency,treasury_type,treasury_maturity) VALUES('TESOURO','Next','BRL','Tesouro IPCA+','2036-01-01')`); err != nil {
		t.Fatalf("different maturity rejected: %v", err)
	}
	if _, err := store.db.Exec(`INSERT INTO asset_identifiers(asset_id,scheme,value) VALUES(1,' cusip ',' 00Ab ')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO asset_identifiers(asset_id,scheme,value) VALUES(2,'CUSIP','00Ab')`); err == nil {
		t.Fatal("normalized identifier duplicate accepted")
	}
	if _, err := store.db.Exec(`INSERT INTO asset_identifiers(asset_id,scheme,value) VALUES(1,'CUSIP','00ab')`); err != nil {
		t.Fatalf("identifier values must preserve case: %v", err)
	}
	assertOriginalIdentifier := func(operation string) {
		t.Helper()
		var id, assetID int64
		var scheme, value string
		if err := store.db.QueryRow(`SELECT id,asset_id,scheme,value FROM asset_identifiers WHERE id=1`).Scan(&id, &assetID, &scheme, &value); err != nil {
			t.Fatalf("%s: original identifier row missing: %v", operation, err)
		}
		if id != 1 || assetID != 1 || scheme != " cusip " || value != " 00Ab " {
			t.Fatalf("%s: original identifier row changed: id=%d asset_id=%d scheme=%q value=%q", operation, id, assetID, scheme, value)
		}
	}
	if _, err := store.db.Exec(`UPDATE asset_identifiers SET asset_id=2 WHERE id=1`); err == nil {
		t.Fatal("identifier owner update accepted")
	}
	assertOriginalIdentifier("owner-only update")
	if _, err := store.db.Exec(`UPDATE asset_identifiers SET scheme='ISIN' WHERE id=1`); err == nil {
		t.Fatal("identifier scheme update accepted")
	}
	assertOriginalIdentifier("scheme-only update")
	if _, err := store.db.Exec(`UPDATE asset_identifiers SET value='changed' WHERE id=1`); err == nil {
		t.Fatal("identifier value update accepted")
	}
	assertOriginalIdentifier("value-only update")
	if _, err := store.db.Exec(`UPDATE asset_identifiers SET asset_id=2,value='changed' WHERE id=1`); err == nil {
		t.Fatal("combined identifier owner and value update accepted")
	}
	assertOriginalIdentifier("combined owner-and-value update")
	if _, err := store.db.Exec(`DELETE FROM asset_identifiers WHERE id=1`); err == nil {
		t.Fatal("identifier deletion accepted")
	}
	assertOriginalIdentifier("delete")
	if _, err := store.db.Exec(`INSERT INTO investments(investment_code,asset_id,category_id,state,valuation_method) VALUES('x',1,?,'ABERTO','COTACAO')`, category.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO investments(investment_code,asset_id,category_id,state,valuation_method) VALUES(' x ',2,?,'ABERTO','COTACAO')`, category.ID); err == nil {
		t.Fatal("trim-equivalent investment code bypassed generated unique key")
	}
	if _, err := store.db.Exec(`UPDATE assets SET symbol='CHANGED' WHERE id=1`); err == nil {
		t.Fatal("asset identity update accepted")
	}
	if _, err := store.db.Exec(`UPDATE investments SET investment_code='changed' WHERE id=1`); err == nil {
		t.Fatal("immutable code update accepted")
	}
}

func TestNormalizedAssetClassTriggersRejectAliases(t *testing.T) {
	store := openTestStore(t)
	cat := newAssetCategory(t, store, "normalized-class")
	execSQL(t, store.db, `INSERT INTO assets(id,asset_class,name,currency) VALUES(1,' '||char(9)||'cDb'||char(13)||' ','Padded CDB','BRL')`)

	if _, err := store.db.Exec(`INSERT INTO investments(investment_code,asset_id,category_id,state,valuation_method) VALUES('missing-contract',1,?,'ABERTO','ESTIMATIVA')`, cat.ID); err == nil {
		t.Fatal("ASCII-padded lowercase CDB estimate without contract accepted")
	}
	if _, err := store.db.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(10,'wrong-method',1,?,'ABERTO','COTACAO',11)`, cat.ID); err == nil {
		t.Fatal("ASCII-padded lowercase CDB with quote method accepted")
	}

	tx, err := store.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(10,'valid-alias-contract',1,?,'ABERTO','MANUAL',11)`, cat.ID); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(`INSERT INTO contracts(id,investment_id,asset_id,contract_kind,issuer,contracted_on,maturity,indexer,rate_value,rate_input_text,rate_unit,convention) VALUES(11,10,1,'CDB','Bank','2025-01-01','2030-01-01','CDI_PERCENT','110','110','PERCENT_OF_CDI','terms')`)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("normalized CDB class did not bind to matching contract: %v", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatalf("normalized CDB contract commit: %v", err)
	}
}

func TestDeferredFixedIncomeContractAndMissingLinkRejected(t *testing.T) {
	store := openTestStore(t)
	cat := newAssetCategory(t, store, "deferred")
	execSQL(t, store.db, `INSERT INTO assets(asset_class,name,currency) VALUES('CDB','Direct CDB','BRL')`)
	assetID := int64(1)
	if _, err := store.db.Exec(`INSERT INTO investments(investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES('absent-contract',?,?,'ABERTO','ESTIMATIVA',NULL)`, assetID, cat.ID); err == nil {
		t.Fatal("CDB estimate without contract ID accepted")
	}
	tx, err := store.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(77,'missing-row',?,?, 'ABERTO','MANUAL',88)`, assetID, cat.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err == nil {
		t.Fatal("deferred FK allowed missing contract row")
	}
	var count int
	if err = store.db.QueryRow("SELECT count(*) FROM investments").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed deferred transaction left investment count=%d err=%v", count, err)
	}
	execSQL(t, store.db, `INSERT INTO assets(asset_class,name,currency,treasury_type,treasury_maturity) VALUES('TESOURO','Treasury','BRL','Tesouro IPCA+','2035-01-01')`)
	wrongTx, err := store.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wrongTx.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(90,'wrong-kind',2,?,'ABERTO','MANUAL',91)`, cat.ID); err != nil {
		t.Fatal(err)
	}
	_, err = wrongTx.Exec(`INSERT INTO contracts(id,investment_id,asset_id,contract_kind,maturity,treasury_type) VALUES(91,90,2,'CDB','2035-01-01','Tesouro IPCA+')`)
	if err == nil {
		t.Fatal("contract kind/class mismatch accepted")
	}
	_ = wrongTx.Rollback()
	badTerms, err := store.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = badTerms.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(92,'missing-terms',1,?,'ABERTO','MANUAL',93)`, cat.ID); err != nil {
		t.Fatal(err)
	}
	_, err = badTerms.Exec(`INSERT INTO contracts(id,investment_id,asset_id,contract_kind,issuer,contracted_on,maturity,indexer,rate_value,rate_input_text,rate_unit,convention) VALUES(93,92,1,'CDB','Bank','2025-01-01','2030-01-01',NULL,'1','1','PERCENT_OF_CDI','terms')`)
	if err == nil {
		t.Fatal("CDB contract with absent indexer accepted")
	}
	_ = badTerms.Rollback()
	badEstimate, err := store.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = badEstimate.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(94,'bad-estimate',1,?,'ABERTO','ESTIMATIVA',95)`, cat.ID); err != nil {
		t.Fatal(err)
	}
	_, err = badEstimate.Exec(`INSERT INTO contracts(id,investment_id,asset_id,contract_kind,issuer,contracted_on,maturity,indexer,rate_value,rate_input_text,rate_unit,convention) VALUES(95,94,1,'CDB','Bank','2025-01-01','2030-01-01','IPCA_PLUS','1','1','ANNUAL_SPREAD_PERCENT','terms')`)
	if err == nil {
		t.Fatal("non-CDI CDB estimate accepted by direct SQL")
	}
	_ = badEstimate.Rollback()
	badTreasury, err := store.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = badTreasury.Exec(`INSERT INTO investments(id,investment_code,asset_id,category_id,state,valuation_method,contract_id) VALUES(96,'wrong-treasury',2,?,'ABERTO','MANUAL',97)`, cat.ID); err != nil {
		t.Fatal(err)
	}
	_, err = badTreasury.Exec(`INSERT INTO contracts(id,investment_id,asset_id,contract_kind,maturity,treasury_type) VALUES(97,96,2,'TESOURO','2035-01-01','Tesouro Selic')`)
	if err == nil {
		t.Fatal("Treasury asset/contract identity mismatch accepted")
	}
	_ = badTreasury.Rollback()
}
