package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/killerquinn/referral-system-go/internal/features/user/dto"
	"github.com/killerquinn/referral-system-go/internal/shared/media"
	sharederrors "github.com/killerquinn/referral-system-go/internal/shared/shared-errors.go"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{
		db: db,
	}
}

func (r *Repository) PullPassword(ctx context.Context, userID uuid.UUID) (cuurentpass []byte, err error) {
	const op = "/internal/features/user/repo.PullOldPassword"

	var oldpassword string

	if err := r.db.QueryRow(ctx, SelectHashedPassword, userID).Scan(&oldpassword); err != nil {
		return nil, fmt.Errorf("%s:%w", op, err)
	}

	return []byte(oldpassword), nil

}

func (r *Repository) ChangePassword(ctx context.Context, userID uuid.UUID, newPassword []byte) (err error) {
	const op = "/internal/features/user/repo.ChangePassword"

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	defer tx.Rollback(ctx)

	result, err := tx.Exec(ctx, UpdateCurrentPassword, string(newPassword), userID)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	affectedRows := result.RowsAffected()
	if affectedRows == 0 {
		return sharederrors.ErrUnnableToChangePassword
	}

	// password changed -> every issued refresh token must stop working
	if _, err := tx.Exec(ctx, DeleteAllUserSessions, userID); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (r *Repository) IfAbleToChangeReferrer(ctx context.Context, userID uuid.UUID) (availableafter *time.Time, err error) {
	const op = "/internal/features/user/repo.IfAbleToChangeReferrer"

	var ableafter *time.Time
	//todo: Add cache there

	if err := r.db.QueryRow(ctx, CheckIfAbleToChangeReferrer, userID).Scan(&ableafter); err != nil {

		return nil, fmt.Errorf("%s:%w", op, err)
	}

	return ableafter, nil
}

func (r *Repository) ChangeCurrentReferrer(ctx context.Context, userID uuid.UUID, refcode string, newTimestamp time.Time) (err error) {
	const op = "/internal/features/user/repo.ChangeCurrentReferrer"

	//checking if user doesnt tries to be referrer to himself
	var referralID string
	var referrerID string
	var currentReferrer *string

	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(42)`); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	if err = tx.QueryRow(ctx, CheckOnSelfReferralAndFindReferrerID, userID, refcode).Scan(&referralID, &currentReferrer, &referrerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {

			return sharederrors.ErrReferrerOrReferralCodeDoesntExist
		}

		return fmt.Errorf("%s:%w", op, err)
	}

	if referralID == referrerID {
		return sharederrors.ErrSelfReferred
	}

	var loop bool
	if err := tx.QueryRow(ctx, CheckReferralLoop, referrerID, userID).Scan(&loop); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	if loop {
		return sharederrors.ErrSelfReferred
	}

	if currentReferrer != nil {
		_, err := tx.Exec(ctx, ClearReferralsOnChange, userID)
		if err != nil {
			return fmt.Errorf("%s:%w", op, err)
		}
	}
	//log.Printf("DEBUG: $1 (referrerID)=%v, $2 (time)=%v, $3 (userID)=%v == $3 (referralID)=%v", referrerID, newTimestamp, userID, referralID)
	//update user table && referrals table
	result, err := tx.Exec(ctx, UpdateUsersReferrer, referrerID, newTimestamp, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {

			return sharederrors.ErrReferrerOrReferralCodeDoesntExist
		}

		return fmt.Errorf("%s:%w", op, err)
	}

	affectedrows := result.RowsAffected()
	if affectedrows == 0 {
		return fmt.Errorf("%s:%s", op, "nothing changed")
	}

	_, err = tx.Exec(ctx, UpdateFollows, userID, referrerID)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (r *Repository) IfReferrerExist(ctx context.Context, refcode string) (err error) {
	const op = "/internal/features/user/repo.IfReferrerExist"

	var exist bool
	if err := r.db.QueryRow(ctx, SelectIfExist, refcode).Scan(&exist); err != nil {
		if errors.Is(err, pgx.ErrNoRows) || !exist {

			return sharederrors.ErrReferrerOrReferralCodeDoesntExist
		}

		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (r *Repository) CheckAndDeleteUsersAccount(ctx context.Context, userID string) error {
	const op = "/internal/features/user/repo/repository.go CheckAndDeleteUsersAccount"

	//To-Do: make two queries within transaction, 1 query deletes all referrals table where he is owner and where he is referral
	//all users with referred by with deleted account must have empty referred by field & last time reffered timestamp have to be reseted
	//then delete user
	//if all is oke - tx.Commit()

	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, UpdateReferralsCooldown, userID); err != nil {

		return fmt.Errorf("%s:%w", op, err)
	}

	if _, err := tx.Exec(ctx, DeleteUser, userID); err != nil {

		return fmt.Errorf("%s:%w", op, err)
	}

	if err := tx.Commit(ctx); err != nil {

		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (r *Repository) WriteUniqueKey(ctx context.Context, userID string, refCode string) (string, error) {
	const op = "/internal/features/user/repo/repository.go WriteUniqueKey"

	var createdKey string

	if err := r.db.QueryRow(ctx, WriteUniqueRefKey, userID, refCode).Scan(&createdKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {

			return "", sharederrors.ErrNotUniqueKey
		}

		return "", fmt.Errorf("%s:%w", op, err)
	}

	return createdKey, nil
}

func (r *Repository) User(ctx context.Context, callerUserID string, username string) (dto.UserItems, error) {
	const op = "/internal/features/user/repo/repository.go User"

	var items dto.UserItems

	if err := r.db.QueryRow(ctx, SelectUser, callerUserID, username).Scan(append([]any{
		&items.Username,
		&items.ReferredBy,
		&items.OwnReferral,
		&items.LastTimeRefUsed,
		&items.IsBlocked,
		&items.CreatedAt,
	}, items.AvatarRow.Targets()...)...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return dto.UserItems{}, sharederrors.ErrUserNotFound
		}
		return dto.UserItems{}, fmt.Errorf("%s:%w", op, err)
	}

	return items, nil
}

func (r *Repository) Self(ctx context.Context, userID string) (item dto.SelfUserItems, err error) {
	const op = "/internal/features/user/repo/repository.go User"

	if err := r.db.QueryRow(ctx, SelectSelf, userID).Scan(append([]any{
		&item.Username,
		&item.ConnectedEmail,
		&item.OwnReferral,
		&item.ReferralCount,
		&item.ReferredBy,
		&item.LastTimeRefUsed,
		&item.IsBlocked,
		&item.EmailVerified,
		&item.CreatedAt,
		&item.LastLogin,
	}, item.AvatarRow.Targets()...)...); err != nil {
		return dto.SelfUserItems{}, fmt.Errorf("%s:%w", op, err)
	}

	return item, err
}

// SetAvatar attaches (uploadID) or removes (nil) the avatar. Returns the previous avatar's upload id
// (nil if there was none) and the new avatar's upload columns.
// sharederrors.ErrInvalidMediaAttachment if the upload isn't the user's ready, public avatar.
func (r *Repository) SetAvatar(ctx context.Context, userID string, uploadID *string) (*string, media.Row, error) {
	const op = "internal/features/user/repo SetAvatar"

	var previous *string
	var row media.Row
	if err := r.db.QueryRow(ctx, SetAvatar, userID, uploadID).Scan(append([]any{&previous}, row.Targets()...)...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, media.Row{}, sharederrors.ErrInvalidMediaAttachment
		}
		return nil, media.Row{}, fmt.Errorf("%s:%w", op, err)
	}
	return previous, row, nil
}
