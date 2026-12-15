package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/killerquinn/referral-system-go/internal/features/follow/dto"
	httpfeatures "github.com/killerquinn/referral-system-go/internal/infrastructure/pkg/http-features"
	sharederrors "github.com/killerquinn/referral-system-go/internal/shared/shared-errors.go"
	"go.uber.org/zap"
)

type followStorage interface {
	GetUserIDByUsername(ctx context.Context, username string) (id string, blocked bool, err error)
	Follow(ctx context.Context, readerID, authorID string) error
	Unfollow(ctx context.Context, readerID, authorID string) error
	RemoveFollower(ctx context.Context, authorID, readerID string) error
	IsFollowing(ctx context.Context, readerID, authorID string) (bool, error)
	CountFollowers(ctx context.Context, authorID string) (int, error)
	ListFollowing(ctx context.Context, readerID string, cursor *time.Time, lastID *string, limit int) ([]dto.FollowUserItem, error)
	ListFollowers(ctx context.Context, authorID string, cursor *time.Time, lastID *string, limit int) ([]dto.FollowUserItem, error)
}

type FollowService struct {
	log     *zap.Logger
	baseurl string
	storage followStorage
}

func New(log *zap.Logger, baseurl string, storage followStorage) *FollowService {
	return &FollowService{
		log:     log,
		baseurl: baseurl,
		storage: storage,
	}
}

func (fs *FollowService) Follow(ctx context.Context, readerID, authorUsername string) error {
	const op = "internal/features/follow/service Follow"

	log := fs.log.With(
		zap.String("op", op),
		zap.String("user_id", readerID),
	)

	authorID, blocked, err := fs.storage.GetUserIDByUsername(ctx, authorUsername)
	if err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			return sharederrors.ErrUserNotFound
		}
		log.Error("unable to get user by username", zap.Error(err))
		return fmt.Errorf("%s:%w", op, err)
	}
	if blocked {
		return sharederrors.ErrUserIsBanned
	}

	if err := fs.storage.Follow(ctx, readerID, authorID); err != nil {
		if errors.Is(err, sharederrors.ErrSelfFollow) {
			return sharederrors.ErrSelfFollow
		}
		log.Error("unable to follow", zap.Error(err))
		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (fs *FollowService) Unfollow(ctx context.Context, readerID, authorUsername string) error {
	const op = "internal/features/follow/service Unfollow"

	log := fs.log.With(
		zap.String("op", op),
		zap.String("user_id", readerID),
	)

	authorID, _, err := fs.storage.GetUserIDByUsername(ctx, authorUsername)
	if err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			return sharederrors.ErrUserNotFound
		}
		log.Error("unable to get user by username", zap.Error(err))
		return fmt.Errorf("%s:%w", op, err)
	}

	if err := fs.storage.Unfollow(ctx, readerID, authorID); err != nil {
		if errors.Is(err, sharederrors.ErrNotFollowing) {
			return sharederrors.ErrNotFollowing
		}
		log.Error("unable to unfollow", zap.Error(err))
		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (fs *FollowService) RemoveFollower(ctx context.Context, authorID, readerUsername string) error {
	const op = "internal/features/follow/service RemoveFollower"

	log := fs.log.With(
		zap.String("op", op),
		zap.String("user_id", authorID),
	)

	readerID, _, err := fs.storage.GetUserIDByUsername(ctx, readerUsername)
	if err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			return sharederrors.ErrUserNotFound
		}
		log.Error("unable to get user by username", zap.Error(err))
		return fmt.Errorf("%s:%w", op, err)
	}

	if err := fs.storage.RemoveFollower(ctx, authorID, readerID); err != nil {
		if errors.Is(err, sharederrors.ErrNotFollower) {
			return sharederrors.ErrNotFollower
		}
		log.Error("unable to remove follower", zap.Error(err))
		return fmt.Errorf("%s:%w", op, err)
	}

	return nil
}

func (fs *FollowService) Status(ctx context.Context, readerID, authorUsername string) (dto.FollowStatusResponse, error) {
	const op = "internal/features/follow/service Status"

	log := fs.log.With(
		zap.String("op", op),
		zap.String("user_id", readerID),
	)

	authorID, blocked, err := fs.storage.GetUserIDByUsername(ctx, authorUsername)
	if err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			return dto.FollowStatusResponse{}, sharederrors.ErrUserNotFound
		}
		log.Error("unable to get user by username", zap.Error(err))
		return dto.FollowStatusResponse{}, fmt.Errorf("%s:%w", op, err)
	}
	if blocked {
		return dto.FollowStatusResponse{}, sharederrors.ErrUserIsBanned
	}

	following, err := fs.storage.IsFollowing(ctx, readerID, authorID)
	if err != nil {
		log.Error("unable to check following", zap.Error(err))
		return dto.FollowStatusResponse{}, fmt.Errorf("%s:%w", op, err)
	}

	followers, err := fs.storage.CountFollowers(ctx, authorID)
	if err != nil {
		log.Error("unable to count followers", zap.Error(err))
		return dto.FollowStatusResponse{}, fmt.Errorf("%s:%w", op, err)
	}

	return dto.FollowStatusResponse{
		Following: following,
		Followers: followers,
	}, nil
}

func (fs *FollowService) ListFollowing(ctx context.Context, readerID string, params dto.FollowListParams) (*dto.FollowListResponse, error) {
	const op = "internal/features/follow/service ListFollowing"

	log := fs.log.With(
		zap.String("op", op),
		zap.String("user_id", readerID),
	)

	if params.Limit <= 0 {
		params.Limit = 20
	}

	if params.Limit > 100 {
		params.Limit = 100
	}

	var cursorTime *time.Time
	var cursorID *string

	if params.Cursor != "" {
		parsedTime, parsedID, err := httpfeatures.ParseCursor(params.Cursor)
		if err != nil {
			return nil, err
		}
		if _, err := uuid.Parse(parsedID); err != nil {
			return nil, sharederrors.ErrInvalidCursorFormat
		}
		cursorTime = &parsedTime
		cursorID = &parsedID
	}

	entities, err := fs.storage.ListFollowing(ctx, readerID, cursorTime, cursorID, params.Limit+1)
	if err != nil {
		log.Error("unable to list following", zap.Error(err))
		return nil, fmt.Errorf("%s:%w", op, err)
	}

	hasMore := false
	var nextCursor *string

	if len(entities) > params.Limit {
		hasMore = true
		entities = entities[:params.Limit]
		last := entities[len(entities)-1]
		raw := fmt.Sprintf("%s|%s", last.FollowedAt.Format(time.RFC3339Nano), last.ID)
		enc := base64.RawURLEncoding.EncodeToString([]byte(raw))
		nextCursor = &enc
	}

	items := make([]dto.FollowUserItem, 0, len(entities))
	for _, e := range entities {
		items = append(items, dto.FollowUserItem{
			Username:   e.Username,
			ProfileURL: httpfeatures.BuildUrl(fs.baseurl, e.Username),
			FollowedAt: e.FollowedAt,
		})
	}

	return &dto.FollowListResponse{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func (fs *FollowService) ListFollowers(ctx context.Context, authorID string, params dto.FollowListParams) (*dto.FollowListResponse, error) {
	const op = "internal/features/follow/service ListFollowers"

	log := fs.log.With(
		zap.String("op", op),
		zap.String("user_id", authorID),
	)

	if params.Limit <= 0 {
		params.Limit = 20
	}

	if params.Limit > 100 {
		params.Limit = 100
	}

	var cursorTime *time.Time
	var cursorID *string

	if params.Cursor != "" {
		parsedTime, parsedID, err := httpfeatures.ParseCursor(params.Cursor)
		if err != nil {
			return nil, err
		}
		if _, err := uuid.Parse(parsedID); err != nil {
			return nil, sharederrors.ErrInvalidCursorFormat
		}
		cursorTime = &parsedTime
		cursorID = &parsedID
	}

	entities, err := fs.storage.ListFollowers(ctx, authorID, cursorTime, cursorID, params.Limit+1)
	if err != nil {
		log.Error("unable to list followers", zap.Error(err))
		return nil, fmt.Errorf("%s:%w", op, err)
	}

	hasMore := false
	var nextCursor *string

	if len(entities) > params.Limit {
		hasMore = true
		entities = entities[:params.Limit]
		last := entities[len(entities)-1]
		raw := fmt.Sprintf("%s|%s", last.FollowedAt.Format(time.RFC3339Nano), last.ID)
		enc := base64.RawURLEncoding.EncodeToString([]byte(raw))
		nextCursor = &enc
	}

	items := make([]dto.FollowUserItem, 0, len(entities))
	for _, e := range entities {
		items = append(items, dto.FollowUserItem{
			Username:   e.Username,
			ProfileURL: httpfeatures.BuildUrl(fs.baseurl, e.Username),
			FollowedAt: e.FollowedAt,
		})
	}

	return &dto.FollowListResponse{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}
