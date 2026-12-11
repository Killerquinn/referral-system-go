package repopackage

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/killerquinn/referral-system-go/internal/domain/auth"
	"github.com/killerquinn/referral-system-go/internal/features/auth/dto"
	sharederrors "github.com/killerquinn/referral-system-go/internal/shared/shared-errors.go"
)

type Repository struct {
	db *pgxpool.Pool
}

// errWrongCode stays inside the repo: callers outside only ever see ErrInvalidCode
var errWrongCode = errors.New("wrong code")

func New(db *pgxpool.Pool) *Repository {
	return &Repository{
		db: db,
	}
}

func (r *Repository) User(ctx context.Context, email string) (auth.User, error) {
	const op = "internal/features/auth/repo User"

	rows, err := r.db.Query(ctx, getUserByEmail, email)
	if err != nil {
		return auth.User{}, fmt.Errorf("%s:%w", op, err)
	}
	defer rows.Close()

	user, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[auth.User])
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.User{}, sharederrors.ErrUserNotFound
		}
		return auth.User{}, fmt.Errorf("%s:%w", op, err)
	}

	return user, nil
}

func (r *Repository) UserExists(ctx context.Context, email string) error { //To-Do: make repository shared to avoid connection collisions and else(I'm building monolith, not microservices)
	const op = "internal/features/auth/repo UserExist"

	var isUserExist bool

	err := r.db.QueryRow(ctx, selectIfUserExist, email).Scan(&isUserExist)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	if isUserExist {
		return sharederrors.ErrUserAlreadyRegistered
	}

	return nil
}

func (r *Repository) SaveNewUser(ctx context.Context, username string, email string, password []byte) (uid string, err error) {
	const op = "internal/features/auth/repo SaveNewUser"

	var id string

	err = r.db.QueryRow(ctx, createUserQuery, username, email, password).Scan(&id)
	if err != nil {
		if pgerr, ok := err.(*pgconn.PgError); ok && pgerr.Code == "23505" {
			return "", sharederrors.ErrUserAlreadyRegistered
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return "", sharederrors.ErrNotUniqueUsername
		}
		return "", fmt.Errorf("%s:%w", op, err)
	}

	return id, nil

}

func (r *Repository) CreateSession(ctx context.Context, userID uuid.UUID, hashedRefreshToken string, userAgent string, clientIP string, expiresAt time.Time) (refreshToken []byte, err error) {
	const op = "internal/features/auth/repo CreateSession"

	var rToken string

	uid := userID.String()

	err = r.db.QueryRow(ctx, postSession, uid, hashedRefreshToken, userAgent, clientIP, expiresAt).Scan(&rToken)
	if err != nil {
		return nil, fmt.Errorf("%s:%w", op, err)
	}

	return []byte(rToken), nil
}

// DeleteSession and DeleteAllSessions are idempotent: deleting an already
// missing session is not an error, the client ends up logged out either way
func (r *Repository) DeleteSession(ctx context.Context, refreshHash string) error {
	const op = "internal/features/auth/repo DeleteSession"

	if _, err := r.db.Exec(ctx, dropSessionByRefreshHash, refreshHash); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	return nil
}

func (r *Repository) DeleteAllSessions(ctx context.Context, userUUID uuid.UUID) error {
	const op = "internal/features/auth/repo DeleteAllSessions"

	if _, err := r.db.Exec(ctx, dropAllUserSessions, userUUID); err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	return nil
}

func (r *Repository) RotateSession(ctx context.Context, givenRefresh string, newRefresh string, ttl time.Time, metadata dto.SessionMetadata) (userID string, err error) {
	const op = "internal/features/auth/repo RotateSession"

	if err := r.db.QueryRow(ctx, rotateSession, givenRefresh, newRefresh, ttl, metadata.UserAgent, metadata.ClientIP).Scan(&userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", sharederrors.ErrInvalidRefresh
		}

		return "", fmt.Errorf("%s:%w", op, err)
	}

	return userID, err
}

func (r *Repository) IssueCode(ctx context.Context, userID, purpose, hexHash string, expiresAt time.Time) error {
	const op = "internal/features/auth/repo UpsertCode"

	res, err := r.db.Exec(ctx, codeUpsert, userID, purpose, hexHash, expiresAt)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	if res.RowsAffected() < 1 {
		return sharederrors.ErrCodeCooldown
	}

	return nil
}

func (r *Repository) IssueSignUpCode(ctx context.Context, email, hexHash string, expiresAt time.Time) error {
	const op = "internal/features/auth/repo UpsertCode"

	res, err := r.db.Exec(ctx, signupCodeUpsert, email, hexHash, expiresAt)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	if res.RowsAffected() < 1 {
		return sharederrors.ErrCodeCooldown
	}

	return nil
}

func (r *Repository) CreateUserWithCode(ctx context.Context, username, email, codeHash string, passHash []byte, maxAttempts int) (string, error) {
	const op = "internal/features/auth/repo CreateUserWithCode"

	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", fmt.Errorf("%s:%w", op, err)
	}
	defer tx.Rollback(ctx)

	// 1. selectSignupCodeForUpdate: нет строки, заблокирован или истёк -> ErrInvalidCode
	// 2. хеш не совпал: processSignupAttemptQuery, COMMIT, вернуть ErrInvalidCode
	// 3. createVerifiedUserQuery, Scan(&id)
	// 4. deleteSignupCode
	// 5. COMMIT, вернуть id

	var (
		foundCodeHash string
		foundAttempts int
		expiresAt     time.Time
		lockedUntil   *time.Time
		id            string
	)
	now := time.Now()

	if err := tx.QueryRow(ctx, selectSignupCodeForUpdate, email).Scan(&foundCodeHash, &expiresAt, &foundAttempts, &lockedUntil); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", sharederrors.ErrInvalidCode
		}
		return "", fmt.Errorf("%s:%w", op, err)
	}

	if lockedUntil != nil && lockedUntil.After(now) {
		return "", sharederrors.ErrInvalidCode
	}

	if !expiresAt.After(now) {
		return "", sharederrors.ErrInvalidCode
	}

	if !hmac.Equal([]byte(foundCodeHash), []byte(codeHash)) {
		if _, err := tx.Exec(ctx, processSignupAttemptQuery, email, maxAttempts); err != nil {
			return "", fmt.Errorf("%s:%w", op, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return "", fmt.Errorf("%s:%w", op, err)
		}
		return "", sharederrors.ErrInvalidCode
	}

	if err := tx.QueryRow(ctx, createVerifiedUserQuery, username, email, passHash).Scan(&id); err != nil {
		if pgerr, ok := err.(*pgconn.PgError); ok && pgerr.Code == "23505" {
			return "", sharederrors.ErrUserAlreadyRegistered
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return "", sharederrors.ErrNotUniqueUsername
		}
		return "", fmt.Errorf("%s:%w", op, err)
	}

	if _, err := tx.Exec(ctx, deleteSignupCode, email); err != nil {
		return "", fmt.Errorf("%s:%w", op, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("%s:%w", op, err)
	}

	return id, nil
}

func (r *Repository) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	const op = "internal/features/auth/repo DeleteExpiredSessions"

	res, err := r.db.Exec(ctx, deleteExpiredSessions)
	if err != nil {
		return 0, fmt.Errorf("%s:%w", op, err)
	}

	return res.RowsAffected(), nil
}

// checkCodeTx is the shared part of "use a code": lock the row, check it, count a wrong guess.
// Must run inside the caller's transaction (the FOR UPDATE lock lives until its COMMIT / ROLLBACK).
//
//   - nil              → the code is right, the caller does its action (and deletes the code) and commits
//   - ErrInvalidCode   → no code / expired / locked: nothing changed, the caller just returns (rollback)
//   - errWrongCode     → wrong guess, attempts were bumped: the caller MUST commit, then return ErrInvalidCode
func checkCodeTx(ctx context.Context, tx pgx.Tx, userID, purpose, codeHash string, maxAttempts int) error {
	now := time.Now()
	var (
		foundCodeHash string
		foundAttempts int
		expiresAt     time.Time
		lockedUntil   *time.Time
	)

	if err := tx.QueryRow(ctx, selectCodeForUpdate, userID, purpose).Scan(&foundCodeHash, &expiresAt, &foundAttempts, &lockedUntil); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sharederrors.ErrInvalidCode
		}
		return err
	}

	if lockedUntil != nil && lockedUntil.After(now) {
		return sharederrors.ErrInvalidCode
	}

	if !expiresAt.After(now) {
		return sharederrors.ErrInvalidCode
	}

	if !hmac.Equal([]byte(foundCodeHash), []byte(codeHash)) {
		if _, err := tx.Exec(ctx, processAttemptQuery, userID, purpose, maxAttempts); err != nil {
			return err
		}
		return errWrongCode
	}

	return nil
}

// useCode runs checkCodeTx + onValid in one transaction. onValid gets the same tx: the action and the
// code deletion commit together, or not at all. A wrong guess is committed (the attempt must count).
func (r *Repository) useCode(ctx context.Context, userID, purpose, codeHash string, maxAttempts int, onValid func(tx pgx.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := checkCodeTx(ctx, tx, userID, purpose, codeHash, maxAttempts); err != nil {
		if errors.Is(err, errWrongCode) {
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			return sharederrors.ErrInvalidCode
		}
		return err
	}

	if err := onValid(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, deleteCode, userID, purpose); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (r *Repository) ResetPasswordWithCode(ctx context.Context, userID, purpose, codeHash string, newPassHash []byte, maxAttempts int) error {
	const op = "internal/features/auth/repo ResetPasswordWithCode"

	err := r.useCode(ctx, userID, purpose, codeHash, maxAttempts, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, updatePassword, userID, newPassHash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, dropAllUserSessions, userID)
		return err
	})
	if err != nil && !errors.Is(err, sharederrors.ErrInvalidCode) {
		return fmt.Errorf("%s:%w", op, err)
	}
	return err
}

func (r *Repository) VerifyEmailWithCode(ctx context.Context, userID, purpose, codeHash string, maxAttempts int) error {
	const op = "internal/features/auth/repo VerifyEmailWithCode"

	err := r.useCode(ctx, userID, purpose, codeHash, maxAttempts, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, markEmailVerified, userID)
		return err
	})
	if err != nil && !errors.Is(err, sharederrors.ErrInvalidCode) {
		return fmt.Errorf("%s:%w", op, err)
	}
	return err
}

// EmailStatus is for the "send verification code" step: the service only has the user id (from the JWT)
// and needs the address to mail to, plus whether it's already verified.
func (r *Repository) EmailStatus(ctx context.Context, userID string) (email string, verified bool, err error) {
	const op = "internal/features/auth/repo EmailStatus"

	var verifiedAt *time.Time
	if err := r.db.QueryRow(ctx, selectEmailStatus, userID).Scan(&email, &verifiedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, sharederrors.ErrUserNotFound
		}
		return "", false, fmt.Errorf("%s:%w", op, err)
	}

	return email, verifiedAt != nil, nil
}
