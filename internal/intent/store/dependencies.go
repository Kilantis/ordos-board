package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
	"code.kilantis.com/ordos-board/internal/validate"
)

// Errors a dependency write can report.
var (
	// ErrDependencyExists reports a dependency that is already recorded.
	ErrDependencyExists = errors.New("this dependency already exists")

	// ErrDependencyCycle reports a dependency that would make work wait for
	// itself, directly or through others.
	ErrDependencyCycle = errors.New("this dependency would make the work wait for itself")

	// ErrNoDependency reports a dependency that is not recorded.
	ErrNoDependency = errors.New("dependency not found")
)

// AddDependency checks both intents and rejects cycles in the same transaction.
func (s *Store) AddDependency(ctx context.Context, id, dependsOn string, now time.Time) error {
	if id == dependsOn {
		return fmt.Errorf("%w: %s", ErrDependencyCycle, id)
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := requireOpen(ctx, tx, id); err != nil {
			return err
		}
		for _, one := range []string{id, dependsOn} {
			if _, err := get(ctx, tx, one); err != nil {
				return err
			}
		}
		closes, err := reaches(ctx, tx, dependsOn, id)
		if err != nil {
			return err
		}
		if closes {
			return fmt.Errorf("%w: %s already depends on %s", ErrDependencyCycle, dependsOn, id)
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO intent_dependencies (intent, depends_on, created) VALUES (?, ?, ?)",
			id, dependsOn, db.Moment(now))
		if err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE CONSTRAINT FAILED") {
			return ErrDependencyExists
		}
		return err
	})
}

// SetDependencies replaces outgoing dependencies atomically and rejects cycles.
// Changed reports whether the dependency set changed.
func (s *Store) SetDependencies(ctx context.Context, id string, dependsOn []string, now time.Time) (changed bool, err error) {
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		changed, err = setDependencies(ctx, tx, id, dependsOn, now)
		return err
	})
	return changed, err
}

func setDependencies(ctx context.Context, tx *sql.Tx, id string, dependsOn []string, now time.Time) (changed bool, err error) {
	seen := map[string]bool{}
	for _, one := range dependsOn {
		if one == id {
			return false, fmt.Errorf("%w: %s", ErrDependencyCycle, id)
		}
		if seen[one] {
			return false, &validate.Errors{Fields: []validate.FieldError{{Field: "dependencies", Want: "distinct intent identifiers", Got: validate.Quote(one)}}}
		}
		seen[one] = true
	}
	err = func() error {
		if err := requireOpen(ctx, tx, id); err != nil {
			return err
		}
		if _, err := get(ctx, tx, id); err != nil {
			return err
		}
		current, err := currentDependencies(ctx, tx, id)
		if err != nil {
			return err
		}
		wanted := map[string]bool{}
		for _, one := range dependsOn {
			wanted[one] = true
		}
		var add, remove []string
		for _, one := range dependsOn {
			if !current[one] {
				add = append(add, one)
			}
		}
		for one := range current {
			if !wanted[one] {
				remove = append(remove, one)
			}
		}
		changed = len(add) > 0 || len(remove) > 0
		for _, one := range remove {
			if _, err := tx.ExecContext(ctx,
				"DELETE FROM intent_dependencies WHERE intent = ? AND depends_on = ?", id, one); err != nil {
				return err
			}
		}
		for _, one := range add {
			if _, err := get(ctx, tx, one); err != nil {
				return err
			}
			closes, err := reaches(ctx, tx, one, id)
			if err != nil {
				return err
			}
			if closes {
				return fmt.Errorf("%w: %s already depends on %s", ErrDependencyCycle, one, id)
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO intent_dependencies (intent, depends_on, created) VALUES (?, ?, ?)",
				id, one, db.Moment(now)); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		return false, err
	}
	return changed, nil
}

// currentDependencies reads what an intent currently depends on, as a set.
func currentDependencies(ctx context.Context, tx *sql.Tx, id string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT depends_on FROM intent_dependencies WHERE intent = ?", id)
	if err != nil {
		return nil, fmt.Errorf("reading the current dependencies: %w", err)
	}
	defer rows.Close()
	current := map[string]bool{}
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			return nil, err
		}
		current[one] = true
	}
	return current, rows.Err()
}

// DeleteDependency removes one recorded dependency.
func (s *Store) DeleteDependency(ctx context.Context, id, dependsOn string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := requireOpen(ctx, tx, id); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx,
			"DELETE FROM intent_dependencies WHERE intent = ? AND depends_on = ?", id, dependsOn)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNoDependency
		}
		return nil
	})
}

// DependenciesOf reads dependencies for several intents in one query.
func (s *Store) DependenciesOf(ctx context.Context, ids []string) (map[string][]string, error) {
	dependencies := map[string][]string{}
	if len(ids) == 0 {
		return dependencies, nil
	}
	values := make([]any, 0, len(ids))
	for _, id := range ids {
		values = append(values, id)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT intent, depends_on FROM intent_dependencies WHERE intent IN ("+db.Placeholders(len(ids))+
				") ORDER BY intent, depends_on", values...)
		if err != nil {
			return fmt.Errorf("reading the dependencies: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var one, dependsOn string
			if err := rows.Scan(&one, &dependsOn); err != nil {
				return err
			}
			dependencies[one] = append(dependencies[one], dependsOn)
		}
		return rows.Err()
	})
	return dependencies, err
}

// reaches checks whether a dependency path connects from to target.
func reaches(ctx context.Context, tx *sql.Tx, from, target string) (bool, error) {
	found := 0
	err := tx.QueryRowContext(ctx,
		"WITH RECURSIVE chain(id) AS ("+
			" SELECT ? UNION"+
			" SELECT d.depends_on FROM intent_dependencies d JOIN chain ON d.intent = chain.id"+
			") SELECT COUNT(*) FROM chain WHERE id = ?", from, target).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("following the dependencies of %s: %w", from, err)
	}
	return found > 0, nil
}

// RelatedIntents returns both directions with two queries, regardless of the number of dependencies.
func (s *Store) RelatedIntents(ctx context.Context, id string) (dependencies, dependents []intent.Intent, err error) {
	err = s.database.Read(ctx, func(tx *sql.Tx) error {
		var err error
		dependencies, err = readRelatedIntents(ctx, tx,
			"SELECT depends_on FROM intent_dependencies WHERE intent = ?", id)
		if err != nil {
			return err
		}
		dependents, err = readRelatedIntents(ctx, tx,
			"SELECT intent FROM intent_dependencies WHERE depends_on = ?", id)
		return err
	})
	return dependencies, dependents, err
}

func readRelatedIntents(ctx context.Context, tx *sql.Tx, related, id string) ([]intent.Intent, error) {
	rows, err := tx.QueryContext(ctx, selectIntent+" WHERE id IN ("+related+") ORDER BY id", id)
	if err != nil {
		return nil, fmt.Errorf("reading related intents: %w", err)
	}
	defer rows.Close()
	found := []intent.Intent{}
	for rows.Next() {
		one, _, err := scan(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, rows.Err()
}
