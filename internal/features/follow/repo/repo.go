package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/killerquinn/referral-system-go/internal/features/follow/dto"
	sharederrors "github.com/killerquinn/referral-system-go/internal/shared/shared-errors.go"
)

const pgCheckViolation = "23514"

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// GetUserIDByUsername turns the username from a request into a user id.
func (r *Repository) GetUserIDByUsername(ctx context.Context, username string) (id string, blocked bool, err error) {
	const op = "internal/features/follow/repo GetUserIDByUsername"

	if err := r.db.QueryRow(ctx, GetUserIDByUsernameQuery, username).Scan(&id, &blocked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, sharederrors.ErrUserNotFound
		}
		return "", false, fmt.Errorf("%s:%w", op, err)
	}
	return id, blocked, nil
}

func (r *Repository) Follow(ctx context.Context, readerID, authorID string) error {
	const op = "internal/features/follow/repo Follow"

	if _, err := r.db.Exec(ctx, FollowQuery, readerID, authorID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgCheckViolation {
			return sharederrors.ErrSelfFollow
		}
		return fmt.Errorf("%s:%w", op, err)
	}
	return nil
}

func (r *Repository) Unfollow(ctx context.Context, readerID, authorID string) error {
	const op = "internal/features/follow/repo Unfollow"

	tag, err := r.db.Exec(ctx, UnfollowQuery, readerID, authorID)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return sharederrors.ErrNotFollowing
	}
	return nil
}

func (r *Repository) RemoveFollower(ctx context.Context, authorID, readerID string) error {
	const op = "internal/features/follow/repo RemoveFollower"

	tag, err := r.db.Exec(ctx, UnfollowQuery, readerID, authorID)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	if tag.RowsAffected() == 0 {
		return sharederrors.ErrNotFollower
	}
	return nil
}

func (r *Repository) IsFollowing(ctx context.Context, readerID, authorID string) (bool, error) {
	const op = "internal/features/follow/repo IsFollowing"

	var following bool
	if err := r.db.QueryRow(ctx, IsFollowingQuery, readerID, authorID).Scan(&following); err != nil {
		return false, fmt.Errorf("%s:%w", op, err)
	}
	return following, nil
}

func (r *Repository) CountFollowers(ctx context.Context, authorID string) (int, error) {
	const op = "internal/features/follow/repo CountFollowers"

	var count int
	if err := r.db.QueryRow(ctx, CountFollowersQuery, authorID).Scan(&count); err != nil {
		return 0, fmt.Errorf("%s:%w", op, err)
	}
	return count, nil
}

// ListFollowing returns up to limit authors readerID follows, newest first.
// cursor/lastID come from the last item of the previous page; nil cursor = first page.
// An empty list is not an error. ProfileURL is filled by the service.
func (r *Repository) ListFollowing(ctx context.Context, readerID string, cursor *time.Time, lastID *string, limit int) ([]dto.FollowUserItem, error) {
	return r.list(ctx, "ListFollowing", ListFollowingQuery, readerID, cursor, lastID, limit)
}

// ListFollowers returns up to limit readers who follow authorID, newest first. Same paging as ListFollowing.
func (r *Repository) ListFollowers(ctx context.Context, authorID string, cursor *time.Time, lastID *string, limit int) ([]dto.FollowUserItem, error) {
	return r.list(ctx, "ListFollowers", ListFollowersQuery, authorID, cursor, lastID, limit)
}

func (r *Repository) list(ctx context.Context, name, query, userID string, cursor *time.Time, lastID *string, limit int) ([]dto.FollowUserItem, error) {
	op := "internal/features/follow/repo " + name

	rows, err := r.db.Query(ctx, query, userID, cursor, lastID, limit)
	if err != nil {
		return nil, fmt.Errorf("%s:%w", op, err)
	}
	defer rows.Close()

	items, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[dto.FollowUserItem])
	if err != nil {
		return nil, fmt.Errorf("%s:%w", op, err)
	}
	return items, nil
}
