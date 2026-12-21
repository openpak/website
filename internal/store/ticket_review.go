package store

import "context"

type GuideOutcome struct {
	Guide                    string
	Answers, Reopens, Repeat int
}

// Use complete seven-day observation windows and never count an abandoned draft as solved.
func (s *PG) GuideOutcomes(ctx context.Context) ([]GuideOutcome, error) {
	rows, err := s.pool.Query(ctx, `SELECT coalesce(substring(m.body from '/videos/en/([a-z0-9-]+)[.]mp4'),'FAQ'),
 count(*),count(*) FILTER(WHERE EXISTS(SELECT 1 FROM ticket_messages r WHERE r.ticket_id=m.ticket_id AND r.id>m.id AND NOT r.staff AND NOT r.internal AND r.created_at<=m.created_at+interval '7 days')),
 count(*) FILTER(WHERE EXISTS(SELECT 1 FROM tickets r WHERE r.account_id=t.account_id AND r.created_at>m.created_at AND r.created_at<=m.created_at+interval '7 days' AND r.category=t.category))
 FROM ticket_messages m JOIN tickets t ON t.id=m.ticket_id WHERE m.author_id='pakka:auto' AND m.staff AND NOT m.internal AND m.created_at>=now()-interval '37 days' AND m.created_at<now()-interval '7 days' GROUP BY 1 ORDER BY 2 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []GuideOutcome
	for rows.Next() {
		var v GuideOutcome
		if err := rows.Scan(&v.Guide, &v.Answers, &v.Reopens, &v.Repeat); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

// RepeatChecks counts only requests explicitly marked by a reviewer.
func (s *PG) RepeatChecks(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM admin_audit WHERE action='ticket.repeat-check' AND created_at>=now()-interval '30 days'`).Scan(&n)
	return n, err
}

func (s *PG) WrongAnswers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM admin_audit WHERE action='ticket.wrong-answer' AND created_at>=now()-interval '30 days'`).Scan(&n)
	return n, err
}
