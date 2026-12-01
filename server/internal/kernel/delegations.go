package kernel

import (
	"context"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (k *Kernel) ListDelegations(ctx context.Context, userID string) ([]domain.UserDelegation, error) {
	return k.drivers.Store.ListDelegationsByUser(ctx, userID)
}

func (k *Kernel) UpsertDelegation(
	ctx context.Context,
	userID, agentID string,
	enabled bool,
	scopes []string,
	allowedRoomIDs []string,
) (domain.UserDelegation, string, error) {
	if agentID == "" {
		agentID = "personal-agent"
	}
	if err := domain.ValidateDelegationScopes(scopes); err != nil {
		return domain.UserDelegation{}, "", err
	}
	existing, ok, err := k.drivers.Store.GetDelegation(ctx, userID, agentID)
	if err != nil {
		return domain.UserDelegation{}, "", err
	}
	now := time.Now().UnixMilli()
	var rawKey string
	if ok {
		existing.Enabled = enabled
		existing.Scopes = append([]string(nil), scopes...)
		existing.AllowedRoomIDs = append([]string(nil), allowedRoomIDs...)
		existing.UpdatedAtMs = now
		if existing.DelegationKeyHash == "" {
			rk, kh, err := auth.GenerateKey("oim_del_")
			if err != nil {
				return domain.UserDelegation{}, "", err
			}
			rawKey = rk
			existing.DelegationKeyHash = kh
		}
		if err := k.drivers.Store.SaveDelegation(ctx, existing); err != nil {
			return domain.UserDelegation{}, "", err
		}
		return existing, rawKey, nil
	}

	rk, kh, err := auth.GenerateKey("oim_del_")
	if err != nil {
		return domain.UserDelegation{}, "", err
	}
	d := domain.UserDelegation{
		UserID:            userID,
		AgentID:           agentID,
		DelegationKeyHash: kh,
		Enabled:           enabled,
		Scopes:            append([]string(nil), scopes...),
		AllowedRoomIDs:    append([]string(nil), allowedRoomIDs...),
		CreatedAtMs:       now,
		UpdatedAtMs:       now,
	}
	if err := k.drivers.Store.SaveDelegation(ctx, d); err != nil {
		return domain.UserDelegation{}, "", err
	}
	return d, rk, nil
}

func (k *Kernel) RotateDelegationKey(ctx context.Context, userID, agentID string) (domain.UserDelegation, string, error) {
	if agentID == "" {
		list, err := k.drivers.Store.ListDelegationsByUser(ctx, userID)
		if err != nil {
			return domain.UserDelegation{}, "", err
		}
		if len(list) == 0 {
			return domain.UserDelegation{}, "", domain.ErrDelegationNotFound
		}
		agentID = list[0].AgentID
	}
	d, ok, err := k.drivers.Store.GetDelegation(ctx, userID, agentID)
	if err != nil {
		return domain.UserDelegation{}, "", err
	}
	if !ok {
		return domain.UserDelegation{}, "", domain.ErrDelegationNotFound
	}
	rk, kh, err := auth.GenerateKey("oim_del_")
	if err != nil {
		return domain.UserDelegation{}, "", err
	}
	d.DelegationKeyHash = kh
	d.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveDelegation(ctx, d); err != nil {
		return domain.UserDelegation{}, "", err
	}
	return d, rk, nil
}
