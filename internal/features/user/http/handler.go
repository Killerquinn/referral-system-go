package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/killerquinn/referral-system-go/internal/features/user/dto"
	httpfeatures "github.com/killerquinn/referral-system-go/internal/infrastructure/pkg/http-features"
	"github.com/killerquinn/referral-system-go/internal/infrastructure/pkg/jwtcontext"
	"github.com/killerquinn/referral-system-go/internal/shared/media"
	sharederrors "github.com/killerquinn/referral-system-go/internal/shared/shared-errors.go"
)

type UserService interface {
	CompareAndChangePassword(ctx context.Context, userID string, oldPassword string, newPassword string) (err error)
	ChangeUsersCurrentReferrer(ctx context.Context, userID string, referralString string) (newTryWillBeAfter time.Duration, err error)
	DeleteAccount(ctx context.Context, userID string, password string) error
	CreateReferralKey(ctx context.Context, userID string, referralkey string) (string, error)
	FindUserByUsername(ctx context.Context, callerUserID string, username string) (dto.UserByUsernameResponse, error)
	GetSelf(ctx context.Context, userID string) (*dto.SelfUser, error)
	SetAvatar(ctx context.Context, userID string, uploadID *string) (*media.File, error)
}
type UserHandler struct {
	uService UserService
}

func NewUserHandler(us UserService) *UserHandler {
	return &UserHandler{uService: us}
}

func Register(r chi.Router, us UserService) {
	_ = NewUserHandler(us)

}

var (
	ErrInvalidCreds = errors.New("Error invalid credentials")
)

func (uh *UserHandler) ChangeUserPassword(w http.ResponseWriter, r *http.Request) {
	const op = "/internal/features/user/http.ChangeUserPassword!"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.ChangeUserPasswordResponse{Message: "unauthorized"})
		return
	}

	var req dto.ChangeUserPasswordRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.ChangeUserPasswordResponse{Message: "Invalid body"})
		return
	}

	if err := ValidateChangePassword(req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.ChangeUserPasswordResponse{Message: fmt.Sprintf("error %s", err)})
		return
	}

	if err := uh.uService.CompareAndChangePassword(r.Context(), userID, req.OldPass, req.NewPass); err != nil {
		if errors.Is(err, sharederrors.ErrInvalidCreds) {
			responseReturn(w, http.StatusForbidden, dto.ChangeUserPasswordResponse{Message: "Invalid credentials"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.ChangeUserPasswordResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, dto.ChangeUserPasswordResponse{Message: "Password successfully changed!"})

}

func (uh *UserHandler) ChangeReferrer(w http.ResponseWriter, r *http.Request) {
	const op = "/internal/features/user/http.ChangeReferrer"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.ChangeReferrerResponse{ReferralCooldown: "", Message: "unauthorized"})
		return
	}

	var req dto.ChangeReferrerRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.ChangeReferrerResponse{ReferralCooldown: "", Message: "invalid request body"})

		return
	}

	refCooldown, err := uh.uService.ChangeUsersCurrentReferrer(r.Context(), userID, req.ReferralCode)
	if err != nil {
		if errors.Is(err, sharederrors.ErrCooldownNotPassedYet) {
			totalHours := int(refCooldown / time.Hour)
			days := totalHours / 24
			hours := totalHours % 24

			resp := dto.ChangeReferrerResponse{
				ReferralCooldown: fmt.Sprintf("%d days, %d hours", days, hours),
				Message:          "Referrer was't changed due cooldown",
			}

			responseReturn(w, http.StatusTooManyRequests, resp)

			return
		}

		if errors.Is(err, sharederrors.ErrReferrerOrReferralCodeDoesntExist) {
			resp := dto.ChangeReferrerResponse{
				ReferralCooldown: "cooldown hasnt been checked",
				Message:          "Referrer wasnt changed, referrer or referral code doesnt exist",
			}

			responseReturn(w, http.StatusNotFound, resp)

			return
		}

		responseReturn(w, http.StatusInternalServerError, dto.ChangeReferrerResponse{})

		return
	}

	totalHours := int(refCooldown / time.Hour)
	days := totalHours / 24
	hours := totalHours % 24

	resp := dto.ChangeReferrerResponse{
		ReferralCooldown: fmt.Sprintf("%d days, %d hours", days, hours),
		Message:          "Referrer successfully changed. New cooldown is set to 30 days",
	}

	responseReturn(w, http.StatusOK, resp)

}

func (uh *UserHandler) CreateUniqueReferralKey(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/user/http/handler.go CreateUniqueReferralKey"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.CreateReferralKeyResponse{Message: "unauthorized"})
		return
	}

	var req dto.CreateReferralKeyRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.CreateReferralKeyResponse{Message: "error invalid body"})
		return
	}

	if err := ValidateReferralKey(req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.CreateReferralKeyResponse{Message: "validation was failed due to length of this key"})
		return
	}

	key, err := uh.uService.CreateReferralKey(r.Context(), userID, req.ReferralKey)
	if err != nil {
		if errors.Is(err, sharederrors.ErrNotUniqueKey) {
			responseReturn(w, http.StatusConflict, dto.CreateReferralKeyResponse{Message: "Key is not unique or you already claimed a key"})
			return
		}
		if errors.Is(err, sharederrors.ErrAccountAlreadyHaveTheKey) {
			responseReturn(w, http.StatusForbidden, dto.CreateReferralKeyResponse{Message: "user already claimed his key"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.CreateReferralKeyResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, dto.CreateReferralKeyResponse{Message: key})
}

func (uh *UserHandler) DeleteUsersAccount(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/user/http/handler.go DeleteUsersAccount"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.DeleteAccountResponse{Message: "status: unauthorized"})
		return
	}

	var req dto.DeleteAccountRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.DeleteAccountResponse{Message: "error invalid body"})
		return
	}

	if err := uh.uService.DeleteAccount(r.Context(), userID, req.Password); err != nil {
		if errors.Is(err, sharederrors.ErrInvalidCreds) {
			responseReturn(w, http.StatusBadRequest, dto.DeleteAccountResponse{Message: "invalid credentials"})
			return
		}

		responseReturn(w, http.StatusInternalServerError, dto.DeleteAccountResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, dto.DeleteAccountResponse{Message: "account successfully deleted"})
}

func (uh *UserHandler) UserByUsername(w http.ResponseWriter, r *http.Request) {
	const op = "internal/features/user/http/handler.go UserByUsername"

	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.UserByUsernameResponse{Message: "first of all - login/register to see account of others"})
		return
	}

	param := chi.URLParam(r, "identifier")

	prepparam := strings.TrimSpace(param)
	if !httpfeatures.ValidUsernameLength(prepparam) {
		if len(prepparam) == 0 {
			resp, err := uh.uService.GetSelf(r.Context(), userID)
			if err != nil {
				responseReturn(w, http.StatusInternalServerError, resp)
				return
			}
			responseReturn(w, http.StatusOK, resp)
			return
		}
		responseReturn(w, http.StatusBadRequest, dto.UserByUsernameResponse{Message: fmt.Sprintf("username must be %d-%d characters long", httpfeatures.UsernameMinLen, httpfeatures.UsernameMaxLen)})
		return
	}

	resp, err := uh.uService.FindUserByUsername(r.Context(), userID, prepparam)
	if err != nil {
		if errors.Is(err, sharederrors.ErrUserNotFound) {
			responseReturn(w, http.StatusNotFound, dto.UserByUsernameResponse{Message: "user with that username doesnt exist"})
			return
		}
		if errors.Is(err, sharederrors.ErrUserIsBanned) {
			responseReturn(w, http.StatusForbidden, dto.UserByUsernameResponse{Message: "user with that username has been banned"})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.UserByUsernameResponse{Message: "internal server error"})
		return
	}

	responseReturn(w, http.StatusOK, resp)
}

// SetAvatar: PUT /user/avatar {"upload_id": "..."} or {"upload_id": null} to remove.
func (uh *UserHandler) SetAvatar(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(jwtcontext.UserIDKey).(string)
	if !ok {
		responseReturn(w, http.StatusUnauthorized, dto.SetAvatarResponse{Message: "unauthorized"})
		return
	}

	var req dto.SetAvatarRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		responseReturn(w, http.StatusBadRequest, dto.SetAvatarResponse{Message: "invalid request body"})
		return
	}

	avatar, err := uh.uService.SetAvatar(r.Context(), userID, req.UploadID)
	if err != nil {
		if errors.Is(err, sharederrors.ErrInvalidMediaAttachment) {
			responseReturn(w, http.StatusBadRequest, dto.SetAvatarResponse{Message: err.Error()})
			return
		}
		responseReturn(w, http.StatusInternalServerError, dto.SetAvatarResponse{Message: "internal server error"})
		return
	}

	msg := "avatar updated"
	if avatar == nil {
		msg = "avatar removed"
	}
	responseReturn(w, http.StatusOK, dto.SetAvatarResponse{Avatar: avatar, Message: msg})
}

func responseReturn(w http.ResponseWriter, status int, resp any, headers ...httpfeatures.Header) {
	w.Header().Set("Content-Type", "application/json")

	for _, h := range headers {
		w.Header().Set(h.Key, h.Value)
	}

	w.WriteHeader(status)
	json.NewEncoder(w).Encode(resp)
}
