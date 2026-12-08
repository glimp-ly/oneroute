package messagingsafetysupport

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type recordedQuery struct {
	sql  string
	args []any
}

type p2StubRow struct {
	scanFn func(dest ...any) error
}

func (r p2StubRow) Scan(dest ...any) error {
	if r.scanFn == nil {
		return pgx.ErrNoRows
	}
	return r.scanFn(dest...)
}

type p2StubRows struct {
	rows   [][]any
	idx    int
	closed bool
	err    error
}

func (r *p2StubRows) Close()                        { r.closed = true }
func (r *p2StubRows) Err() error                    { return r.err }
func (r *p2StubRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }
func (r *p2StubRows) FieldDescriptions() []pgconn.FieldDescription {
	return nil
}
func (r *p2StubRows) Values() ([]any, error) { return nil, nil }
func (r *p2StubRows) RawValues() [][]byte    { return nil }
func (r *p2StubRows) Conn() *pgx.Conn        { return nil }

func (r *p2StubRows) Next() bool {
	if r.idx >= len(r.rows) {
		return false
	}
	r.idx++
	return true
}

func (r *p2StubRows) Scan(dest ...any) error {
	row := r.rows[r.idx-1]
	if len(dest) != len(row) {
		return fmt.Errorf("scan dest count %d != row count %d", len(dest), len(row))
	}
	for i := range dest {
		switch d := dest[i].(type) {
		case *uuid.UUID:
			*d = row[i].(uuid.UUID)
		case *bool:
			*d = row[i].(bool)
		case *string:
			*d = row[i].(string)
		case **string:
			*d = row[i].(*string)
		case *time.Time:
			*d = row[i].(time.Time)
		case **time.Time:
			*d = row[i].(*time.Time)
		default:
			return fmt.Errorf("unsupported scan dest type %T", dest[i])
		}
	}
	return nil
}

type p2RecordingDB struct {
	queries    []recordedQuery
	queryRowFn func(ctx context.Context, sql string, args ...any) pgx.Row
	queryFn    func(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (db *p2RecordingDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	db.queries = append(db.queries, recordedQuery{sql: sql, args: args})
	return pgconn.CommandTag{}, nil
}

func (db *p2RecordingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	db.queries = append(db.queries, recordedQuery{sql: sql, args: args})
	if db.queryFn != nil {
		return db.queryFn(ctx, sql, args...)
	}
	return &p2StubRows{}, nil
}

func (db *p2RecordingDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	db.queries = append(db.queries, recordedQuery{sql: sql, args: args})
	if db.queryRowFn != nil {
		return db.queryRowFn(ctx, sql, args...)
	}
	return p2StubRow{}
}

func normalizeSQL(s string) string {
	return strings.Join(strings.Fields(strings.ToUpper(s)), " ")
}

func TestRepositoryGetUserChatsUsesLateralAndLimit50(t *testing.T) {
	now := time.Now().UTC()
	chatID := uuid.New()
	reservaID := uuid.New()
	msg := "Nos vemos en el punto de encuentro"

	stub := &p2RecordingDB{
		queryFn: func(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
			return &p2StubRows{
				rows: [][]any{
					{chatID, reservaID, true, now, (*time.Time)(nil), &msg, &now},
				},
			}, nil
		},
	}
	repo := &Repository{queryDB: stub}

	chats, err := repo.GetUserChats(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("GetUserChats returned error: %v", err)
	}
	if len(chats) != 1 || chats[0].UltimoMensaje == nil || *chats[0].UltimoMensaje != msg {
		t.Fatalf("unexpected scanned chats: %+v", chats)
	}
	if len(stub.queries) != 1 {
		t.Fatalf("expected 1 query, got %d", len(stub.queries))
	}

	norm := normalizeSQL(stub.queries[0].sql)
	requiredFragments := []string{
		"LEFT JOIN LATERAL",
		"FROM MENSAJE_CHAT M",
		"WHERE M.CHAT_ID = C.ID",
		"ORDER BY M.ENVIADO_AT DESC",
		"LIMIT 1",
		"LM ON TRUE",
		"ORDER BY C.CREATED_AT DESC",
		"LIMIT 50",
	}
	for _, frag := range requiredFragments {
		if !strings.Contains(norm, frag) {
			t.Fatalf("GetUserChats SQL missing %q in: %s", frag, norm)
		}
	}
	if strings.Contains(norm, "(SELECT M.CONTENIDO") || strings.Contains(norm, "(SELECT M.ENVIADO_AT") {
		t.Fatalf("GetUserChats SQL still contains correlated subqueries: %s", norm)
	}
}

func TestRepositoryGetReceivedReportsUsesLimit100(t *testing.T) {
	stub := &p2RecordingDB{
		queryRowFn: func(_ context.Context, sql string, _ ...any) pgx.Row {
			if strings.Contains(sql, "FROM configuracion") {
				return p2StubRow{scanFn: func(dest ...any) error {
					*(dest[0].(*int)) = 7
					return nil
				}}
			}
			return p2StubRow{}
		},
	}
	repo := &Repository{queryDB: stub}

	if _, err := repo.GetReceivedReports(context.Background(), uuid.New()); err != nil {
		t.Fatalf("GetReceivedReports returned error: %v", err)
	}
	if len(stub.queries) < 2 {
		t.Fatalf("expected at least 2 queries, got %d", len(stub.queries))
	}

	norm := normalizeSQL(stub.queries[1].sql)
	if !strings.Contains(norm, "FROM REPORTE") || !strings.Contains(norm, "ORDER BY CREATED_AT DESC LIMIT 100") {
		t.Fatalf("GetReceivedReports SQL missing LIMIT 100: %s", norm)
	}
}

func TestRepositoryGetUserTicketsUsesLimit100(t *testing.T) {
	stub := &p2RecordingDB{}
	repo := &Repository{queryDB: stub}

	if _, err := repo.GetUserTickets(context.Background(), uuid.New()); err != nil {
		t.Fatalf("GetUserTickets returned error: %v", err)
	}
	if len(stub.queries) != 1 {
		t.Fatalf("expected 1 query, got %d", len(stub.queries))
	}

	norm := normalizeSQL(stub.queries[0].sql)
	if !strings.Contains(norm, "FROM TICKET_SOPORTE") || !strings.Contains(norm, "ORDER BY UPDATED_AT DESC LIMIT 100") {
		t.Fatalf("GetUserTickets SQL missing LIMIT 100: %s", norm)
	}
}

func TestRepositoryGetTicketMessagesUsesLimit200(t *testing.T) {
	ownerID := uuid.New()
	ticketID := uuid.New()
	stub := &p2RecordingDB{
		queryRowFn: func(_ context.Context, sql string, _ ...any) pgx.Row {
			if strings.Contains(sql, "FROM ticket_soporte") {
				return p2StubRow{scanFn: func(dest ...any) error {
					*(dest[0].(*uuid.UUID)) = ownerID
					return nil
				}}
			}
			return p2StubRow{}
		},
	}
	repo := &Repository{queryDB: stub}

	if _, err := repo.GetTicketMessages(context.Background(), ticketID, ownerID); err != nil {
		t.Fatalf("GetTicketMessages returned error: %v", err)
	}
	if len(stub.queries) != 2 {
		t.Fatalf("expected 2 queries, got %d", len(stub.queries))
	}

	norm := normalizeSQL(stub.queries[1].sql)
	if !strings.Contains(norm, "FROM TICKET_MENSAJE") || !strings.Contains(norm, "ORDER BY TM.CREATED_AT ASC LIMIT 200") {
		t.Fatalf("GetTicketMessages SQL missing LIMIT 200: %s", norm)
	}
}

func TestRepositoryGetChatMessagesEnforcesLimitCeiling(t *testing.T) {
	chatID := uuid.New()
	userID := uuid.New()
	driverID := uuid.New()
	reservaID := uuid.New()

	cases := []struct {
		name       string
		inLimit    int
		inOffset   int
		wantLimit  int
		wantOffset int
	}{
		{name: "clamps above 100", inLimit: 500, inOffset: 20, wantLimit: 100, wantOffset: 20},
		{name: "defaults zero limit to 50", inLimit: 0, inOffset: -5, wantLimit: 50, wantOffset: 0},
		{name: "preserves valid limit", inLimit: 25, inOffset: 50, wantLimit: 25, wantOffset: 50},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &p2RecordingDB{
				queryRowFn: func(_ context.Context, _ string, _ ...any) pgx.Row {
					return p2StubRow{scanFn: func(dest ...any) error {
						*(dest[0].(*uuid.UUID)) = chatID
						*(dest[1].(*uuid.UUID)) = userID
						*(dest[2].(*uuid.UUID)) = driverID
						return nil
					}}
				},
			}
			repo := &Repository{queryDB: stub}

			if _, err := repo.GetChatMessages(context.Background(), reservaID, userID, tc.inLimit, tc.inOffset); err != nil {
				t.Fatalf("GetChatMessages returned error: %v", err)
			}
			if len(stub.queries) != 2 {
				t.Fatalf("expected 2 queries, got %d", len(stub.queries))
			}

			msgQuery := stub.queries[1]
			norm := normalizeSQL(msgQuery.sql)
			if !strings.Contains(norm, "LIMIT $2 OFFSET $3") {
				t.Fatalf("GetChatMessages SQL missing LIMIT $2 OFFSET $3: %s", norm)
			}
			if gotLimit := msgQuery.args[1].(int); gotLimit != tc.wantLimit {
				t.Fatalf("limit arg = %d, want %d", gotLimit, tc.wantLimit)
			}
			if gotOffset := msgQuery.args[2].(int); gotOffset != tc.wantOffset {
				t.Fatalf("offset arg = %d, want %d", gotOffset, tc.wantOffset)
			}
		})
	}
}

func TestLimaLocationCachesPointer(t *testing.T) {
	first := limaLocation()
	if first == nil {
		t.Fatal("limaLocation() returned nil")
	}

	const workers = 16
	results := make([]*time.Location, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			results[idx] = limaLocation()
		}(i)
	}
	wg.Wait()

	for i, loc := range results {
		if loc != first {
			t.Fatalf("worker %d got pointer %p, want cached pointer %p", i, loc, first)
		}
	}
}
