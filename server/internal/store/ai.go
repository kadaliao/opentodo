package store

import "context"

// AIUsage is one user's AI relay use on one day.
type AIUsage struct {
	Requests     int
	InputTokens  int
	OutputTokens int
}

// ReserveAIRequest counts one upstream request for userID on day, unless
// that would take the user past limit or everyone past globalLimit; then
// nothing is counted and ok is false. remaining is what's left after this
// request (the smaller of the two). The transaction is short and committed
// before the request is forwarded.
func (s *Store) ReserveAIRequest(ctx context.Context, userID, day string, limit, globalLimit int) (remaining int, ok bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	var used, total int
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO ai_usage (user_id, day, requests) VALUES (?, ?, 1)
		 ON CONFLICT (user_id, day) DO UPDATE SET requests = requests + 1
		 RETURNING requests`, userID, day).Scan(&used); err != nil {
		return 0, false, err
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(requests), 0) FROM ai_usage WHERE day = ?`, day).Scan(&total); err != nil {
		return 0, false, err
	}
	if used > limit || total > globalLimit {
		return 0, false, nil // rolled back
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return min(limit-used, globalLimit-total), true, nil
}

// AddAITokens adds a finished request's token counts to userID's day.
func (s *Store) AddAITokens(ctx context.Context, userID, day string, in, out int) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE ai_usage SET input_tokens = input_tokens + ?, output_tokens = output_tokens + ?
		  WHERE user_id = ? AND day = ?`, in, out, userID, day)
	return err
}

// AIUsage returns userID's use on day (zero if none).
func (s *Store) AIUsage(ctx context.Context, userID, day string) (AIUsage, error) {
	var u AIUsage
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(requests), 0), COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0)
		   FROM ai_usage WHERE user_id = ? AND day = ?`, userID, day).
		Scan(&u.Requests, &u.InputTokens, &u.OutputTokens)
	return u, err
}

// AIRequestsOn is everyone's request count on day.
func (s *Store) AIRequestsOn(ctx context.Context, day string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(requests), 0) FROM ai_usage WHERE day = ?`, day).Scan(&n)
	return n, err
}

// RefundAIRequest gives back a request counted by ReserveAIRequest, when
// upstream failed before answering. It never goes below zero.
func (s *Store) RefundAIRequest(ctx context.Context, userID, day string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE ai_usage SET requests = MAX(requests - 1, 0) WHERE user_id = ? AND day = ?`, userID, day)
	return err
}
