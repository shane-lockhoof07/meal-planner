package store

import "context"

// Feedback is what the household thought of a meal.
type Feedback struct {
	Date, Meal, RecipeID string
	Liked                *bool   // nil = not said
	Size                 string  // of the servings: small, right or big; "" = not said
	Made                 float64 // how much there was, as a share of what the settings asked for
}

// Feedback reads all that was said about meals, the oldest meal first.
func (s *Store) Feedback(ctx context.Context) ([]Feedback, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT to_char(meal_date, 'YYYY-MM-DD'), meal, recipe_id, liked, size, made FROM feedback
		ORDER BY meal_date, updated_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Feedback
	for rows.Next() {
		var x Feedback
		if err := rows.Scan(&x.Date, &x.Meal, &x.RecipeID, &x.Liked, &x.Size, &x.Made); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SaveFeedback replaces what was said about a meal; saying nothing takes it back.
func (s *Store) SaveFeedback(ctx context.Context, x Feedback) error {
	if x.Liked == nil && x.Size == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM feedback WHERE meal_date = $1::date AND meal = $2 AND recipe_id = $3`, x.Date, x.Meal, x.RecipeID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO feedback (meal_date, meal, recipe_id, liked, size, made) VALUES ($1::date, $2, $3, $4, $5, $6)
		ON CONFLICT (meal_date, meal, recipe_id) DO UPDATE SET liked = $4, size = $5, made = $6, updated_at = now()`, x.Date, x.Meal, x.RecipeID, x.Liked, x.Size, x.Made)
	return err
}
