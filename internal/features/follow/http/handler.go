package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/killerquinn/referral-system-go/internal/features/follow/dto"
	httpfeatures "github.com/killerquinn/referral-system-go/internal/infrastructure/pkg/http-features"
	"github.com/killerquinn/referral-system-go/internal/infrastructure/pkg/jwtcontext"
	sharederrors "github.com/killerquinn/referral-system-go/internal/shared/shared-errors.go"
)

type FollowService interface {
	Follow(ctx context.Context, readerID, authorUsername string) error
	Unfollow(ctx context.Context, readerID, authorUsername string) error
	RemoveFollower(ctx context.Context, authorID, readerUsername string) error
	Status(ctx context.Context, readerID, authorUsername string) (dto.FollowStatusResponse, error)
	ListFollowing(ctx context.Context, readerID string, params dto.FollowListParams) (*dto.FollowListResponse, error)
	ListFollowers(ctx context.Context, authorID string, params dto.FollowListParams) (*dto.FollowListResponse, error)
}

type FollowHandler struct {
	fService FollowService
}

func NewFollowHandler(fs FollowService) *FollowHandler {
	return &FollowHandler{fService: fs}
}

const (
	defaultLimit = 20
	maxLimit     = 100
)

func (fh *FollowHandler) Follow(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/follow/http Follow"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.FollowResponse{Message: "unauthorized"})
		return
	}

	var req dto.FollowRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.FollowResponse{Message: "invalid request body"})
		return
	}

	username := strings.TrimSpace(req.Username)
	if !httpfeatures.ValidUsernameLength(username) {
		responseReturn(w, http.StatusBadRequest, dto.FollowResponse{Message: fmt.Sprintf("username must be %d-%d characters long", httpfeatures.UsernameMinLen, httpfeatures.UsernameMaxLen)})
		return
	}

	if err := fh.fService.Follow(r.Context(), userID, username); err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			responseReturn(w, http.StatusNotFound, dto.FollowResponse{Message: "user not found"})
			return
		}
		if errors.Is(err, sharederrors.ErrUserIsBanned) {
			responseReturn(w, http.StatusForbidden, dto.FollowResponse{Message: "user is banned"})
			return
		}
		if errors.Is(err, sharederrors.ErrSelfFollow) {
			responseReturn(w, http.StatusBadRequest, dto.FollowResponse{Message: "you can't follow yourself"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.FollowResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, dto.FollowResponse{Following: true, Message: "successfully followed"})
}

func (fh *FollowHandler) Unfollow(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/follow/http Unfollow"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.FollowResponse{Message: "unauthorized"})
		return
	}

	username := strings.TrimSpace(chi.URLParam(r, "username"))
	if !httpfeatures.ValidUsernameLength(username) {
		responseReturn(w, http.StatusBadRequest, dto.FollowResponse{Message: fmt.Sprintf("username must be %d-%d characters long", httpfeatures.UsernameMinLen, httpfeatures.UsernameMaxLen)})
		return
	}

	if err := fh.fService.Unfollow(r.Context(), userID, username); err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			responseReturn(w, http.StatusNotFound, dto.FollowResponse{Message: "user not found"})
			return
		}
		if errors.Is(err, sharederrors.ErrNotFollowing) {
			responseReturn(w, http.StatusNotFound, dto.FollowResponse{Message: "you are not following this author"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.FollowResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, dto.FollowResponse{Following: false, Message: "successfully unfollowed"})
}

func (fh *FollowHandler) RemoveFollower(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/follow/http RemoveFollower"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.RemoveFollowerResponse{Message: "unauthorized"})
		return
	}

	username := strings.TrimSpace(chi.URLParam(r, "username"))
	if !httpfeatures.ValidUsernameLength(username) {
		responseReturn(w, http.StatusBadRequest, dto.RemoveFollowerResponse{Message: fmt.Sprintf("username must be %d-%d characters long", httpfeatures.UsernameMinLen, httpfeatures.UsernameMaxLen)})
		return
	}

	if err := fh.fService.RemoveFollower(r.Context(), userID, username); err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			responseReturn(w, http.StatusNotFound, dto.RemoveFollowerResponse{Message: "user not found"})
			return
		}
		if errors.Is(err, sharederrors.ErrNotFollower) {
			responseReturn(w, http.StatusNotFound, dto.RemoveFollowerResponse{Message: "this user is not following you"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.RemoveFollowerResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, dto.RemoveFollowerResponse{Message: "follower successfully removed"})
}

func (fh *FollowHandler) Status(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/follow/http Status"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, httpfeatures.ErrorResponse{Message: "unauthorized"})
		return
	}

	username := strings.TrimSpace(chi.URLParam(r, "username"))
	if !httpfeatures.ValidUsernameLength(username) {
		responseReturn(w, http.StatusBadRequest, httpfeatures.ErrorResponse{Message: fmt.Sprintf("username must be %d-%d characters long", httpfeatures.UsernameMinLen, httpfeatures.UsernameMaxLen)})
		return
	}

	resp, err := fh.fService.Status(r.Context(), userID, username)
	if err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			responseReturn(w, http.StatusNotFound, httpfeatures.ErrorResponse{Message: "user not found"})
			return
		}
		if errors.Is(err, sharederrors.ErrUserIsBanned) {
			responseReturn(w, http.StatusForbidden, httpfeatures.ErrorResponse{Message: "user is banned"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, httpfeatures.ErrorResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, resp)
}

func (fh *FollowHandler) ListFollowing(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/follow/http ListFollowing"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, httpfeatures.ErrorResponse{Message: "unauthorized"})
		return
	}

	params := dto.FollowListParams{
		Cursor: r.URL.Query().Get("cursor"),
		Limit:  parseLimit(r.URL.Query().Get("limit")),
	}

	resp, err := fh.fService.ListFollowing(r.Context(), userID, params)
	if err != nil {
		if errors.Is(err, sharederrors.ErrInvalidCursorFormat) {
			responseReturn(w, http.StatusBadRequest, httpfeatures.ErrorResponse{Message: "invalid cursor format"})
			return
		}
		if errors.Is(err, sharederrors.ErrInvalidCursorTime) {
			responseReturn(w, http.StatusBadRequest, httpfeatures.ErrorResponse{Message: "invalid time of cursor"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, httpfeatures.ErrorResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, resp)
}

func (fh *FollowHandler) ListFollowers(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/follow/http ListFollowers"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, httpfeatures.ErrorResponse{Message: "unauthorized"})
		return
	}

	params := dto.FollowListParams{
		Cursor: r.URL.Query().Get("cursor"),
		Limit:  parseLimit(r.URL.Query().Get("limit")),
	}

	resp, err := fh.fService.ListFollowers(r.Context(), userID, params)
	if err != nil {
		if errors.Is(err, sharederrors.ErrInvalidCursorFormat) {
			responseReturn(w, http.StatusBadRequest, httpfeatures.ErrorResponse{Message: "invalid cursor format"})
			return
		}
		if errors.Is(err, sharederrors.ErrInvalidCursorTime) {
			responseReturn(w, http.StatusBadRequest, httpfeatures.ErrorResponse{Message: "invalid time of cursor"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, httpfeatures.ErrorResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, resp)
}

func responseReturn(w http.ResponseWriter, status int, resp any, headers ...httpfeatures.Header) {
	w.Header().Set("Content-Type", "application/json")

	for _, h := range headers {
		w.Header().Set(h.Key, h.Value)
	}

	w.WriteHeader(status)
	json.NewEncoder(w).Encode(resp)
}

func parseLimit(limitStr string) int {
	if limitStr == "" {
		return defaultLimit
	}

	limit, err := strconv.Atoi(limitStr)
	if err != nil {
		return defaultLimit
	}

	if limit <= 0 {
		return defaultLimit
	}

	if limit > maxLimit {
		return maxLimit
	}

	return limit
}
