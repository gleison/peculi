package storage

import (
	"context"
	"database/sql"

	"github.com/gleison/peculi/internal/app"
	"github.com/gleison/peculi/internal/domain"
)

type categories struct{ db *sql.DB }

var _ app.CategoryRepository = (*categories)(nil)

func (r *categories) Create(ctx context.Context, category domain.Category) (domain.Category, error) {
	if err := category.Validate(); err != nil {
		return domain.Category{}, err
	}
	if category.ID != 0 {
		return domain.Category{}, domain.ErrInvalidCategory
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Category{}, storageError(err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "INSERT INTO categories(code, name, archived) VALUES (?, ?, ?)", category.Code, category.Name, category.Archived)
	if err != nil {
		return domain.Category{}, storageError(err)
	}
	category.ID, err = result.LastInsertId()
	if err != nil {
		return domain.Category{}, storageError(err)
	}
	if err := replaceGoal(ctx, tx, category.ID, category.Goal); err != nil {
		return domain.Category{}, storageError(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.Category{}, storageError(err)
	}
	return category, nil
}

func (r *categories) Rename(ctx context.Context, id int64, name string) error {
	if id <= 0 || (domain.Category{Code: "valid", Name: name}).Validate() != nil {
		return domain.ErrInvalidCategory
	}
	return updateCategoryField(ctx, r.db, "UPDATE categories SET name = ? WHERE id = ?", name, id)
}

func (r *categories) Archive(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrInvalidCategory
	}
	return updateCategoryField(ctx, r.db, "UPDATE categories SET archived = 1 WHERE id = ?", id)
}

func (r *categories) SetGoal(ctx context.Context, id int64, goal *domain.Goal) error {
	if id <= 0 || (goal != nil && goal.Validate() != nil) {
		return domain.ErrInvalidGoal
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return storageError(err)
	}
	defer tx.Rollback()
	if _, err := scanCategory(tx.QueryRowContext(ctx, selectCategories+" WHERE c.id = ?", id)); err != nil {
		return err
	}
	if err := replaceGoal(ctx, tx, id, goal); err != nil {
		return storageError(err)
	}
	return storageError(tx.Commit())
}

func updateCategoryField(ctx context.Context, db *sql.DB, query string, args ...any) error {
	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return storageError(err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return storageError(err)
	}
	if rows == 0 {
		return app.ErrNotFound
	}
	return nil
}

func replaceGoal(ctx context.Context, tx *sql.Tx, id int64, goal *domain.Goal) error {
	if goal == nil {
		_, err := tx.ExecContext(ctx, "DELETE FROM category_goals WHERE category_id = ?", id)
		return err
	}
	var date any
	if goal.TargetDate != nil {
		date = string(*goal.TargetDate)
	}
	value, err := goal.Total.Decimal()
	if err != nil {
		return app.ErrStorage
	}
	total, err := decimalText(&value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO category_goals(category_id, total, currency, target_date) VALUES (?, ?, ?, ?)
 ON CONFLICT(category_id) DO UPDATE SET total = excluded.total, currency = excluded.currency, target_date = excluded.target_date`, id, total, string(goal.Currency), date)
	return err
}

const selectCategories = `SELECT c.id, c.code, c.name, c.archived, g.total, g.currency, g.target_date
 FROM categories c LEFT JOIN category_goals g ON g.category_id = c.id`

type rowScanner interface{ Scan(...any) error }

func scanCategory(row rowScanner) (domain.Category, error) {
	var category domain.Category
	var total, currency, date sql.NullString
	if err := row.Scan(&category.ID, &category.Code, &category.Name, &category.Archived, &total, &currency, &date); err != nil {
		return domain.Category{}, storageError(err)
	}
	value, err := scanDecimalText(total)
	if err != nil {
		return domain.Category{}, err
	}
	if value != nil {
		money, err := domain.ParseMoney(value.String())
		if err != nil {
			return domain.Category{}, app.ErrStorage
		}
		category.Goal = &domain.Goal{Total: money, Currency: domain.Currency(currency.String)}
		if date.Valid {
			target := domain.CivilDate(date.String)
			category.Goal.TargetDate = &target
		}
	}
	if err := category.Validate(); err != nil {
		return domain.Category{}, app.ErrStorage
	}
	return category, nil
}

func (r *categories) Get(ctx context.Context, id int64) (domain.Category, error) {
	return scanCategory(r.db.QueryRowContext(ctx, selectCategories+" WHERE c.id = ?", id))
}

func (r *categories) List(ctx context.Context) ([]domain.Category, error) {
	rows, err := r.db.QueryContext(ctx, selectCategories+" ORDER BY c.id")
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	result := make([]domain.Category, 0)
	for rows.Next() {
		category, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, category)
	}
	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}
	return result, nil
}
