package integrationtest

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	apicredentialapp "github.com/dujiao-next/internal/modules/apicredential/application"
	apicredentialcontract "github.com/dujiao-next/internal/modules/apicredential/contract"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	apicredentialgormstore "github.com/dujiao-next/internal/modules/apicredential/infrastructure/gormstore"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupApiCredentialServiceTest(t *testing.T) (*apicredentialapp.Service, apicredentialcontract.Repository, *gorm.DB) {
	t.Helper()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&apicredentialdomain.ApiCredential{}); err != nil {
		t.Fatalf("auto migrate api credential failed: %v", err)
	}

	repo := apicredentialgormstore.New(db)
	return apicredentialapp.NewService(repo), repo, db
}

func TestApiCredentialServiceApplyCreatesPendingRecordWhenMissing(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)

	cred, err := svc.Apply(1001)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if cred == nil {
		t.Fatal("expected credential, got nil")
	}
	if cred.Status != constants.ApiCredentialStatusPendingReview {
		t.Fatalf("expected status %s, got %s", constants.ApiCredentialStatusPendingReview, cred.Status)
	}
	if cred.UserID != 1001 {
		t.Fatalf("expected user id 1001, got %d", cred.UserID)
	}

	stored, err := repo.GetByUserID(1001)
	if err != nil {
		t.Fatalf("get by user id failed: %v", err)
	}
	if stored == nil {
		t.Fatal("expected stored credential, got nil")
	}
}

func TestApiCredentialServiceApplyRestoresDeletedCredential(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)
	now := time.Now()

	cred := &apicredentialdomain.ApiCredential{
		UserID:       1002,
		ApiKey:       "legacy-key",
		ApiSecret:    "legacy-secret",
		Status:       constants.ApiCredentialStatusApproved,
		RejectReason: "legacy reason",
		ApprovedAt:   &now,
		LastUsedAt:   &now,
		IsActive:     true,
	}
	if err := repo.Create(cred); err != nil {
		t.Fatalf("create credential failed: %v", err)
	}
	if err := repo.Delete(cred.ID); err != nil {
		t.Fatalf("delete credential failed: %v", err)
	}

	reapplied, err := svc.Apply(1002)
	if err != nil {
		t.Fatalf("reapply failed: %v", err)
	}
	if reapplied.ID != cred.ID {
		t.Fatalf("expected to reuse credential id %d, got %d", cred.ID, reapplied.ID)
	}
	if reapplied.Status != constants.ApiCredentialStatusPendingReview {
		t.Fatalf("expected status %s, got %s", constants.ApiCredentialStatusPendingReview, reapplied.Status)
	}
	if reapplied.ApiKey == "" || reapplied.ApiKey == "legacy-key" {
		t.Fatalf("expected new api key, got %q", reapplied.ApiKey)
	}
	if reapplied.ApiSecret != "" {
		t.Fatalf("expected api secret to be cleared, got %q", reapplied.ApiSecret)
	}
	if reapplied.RejectReason != "" {
		t.Fatalf("expected reject reason cleared, got %q", reapplied.RejectReason)
	}
	if reapplied.ApprovedAt != nil || reapplied.LastUsedAt != nil {
		t.Fatal("expected approved_at and last_used_at cleared")
	}
	if reapplied.IsActive {
		t.Fatal("expected inactive credential after reapply")
	}
	if reapplied.DeletedAt != nil {
		t.Fatal("expected deleted_at to be cleared")
	}

	stored, err := repo.GetByUserID(1002)
	if err != nil {
		t.Fatalf("get by user id failed: %v", err)
	}
	if stored == nil {
		t.Fatal("expected restored credential to be queryable")
	}
	if stored.ID != cred.ID {
		t.Fatalf("expected stored credential id %d, got %d", cred.ID, stored.ID)
	}
}

func TestApiCredentialServiceApplyResetsRejectedCredential(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)
	now := time.Now()

	cred := &apicredentialdomain.ApiCredential{
		UserID:       1003,
		ApiKey:       "old-key",
		ApiSecret:    "old-secret",
		Status:       constants.ApiCredentialStatusRejected,
		RejectReason: "missing docs",
		ApprovedAt:   &now,
		LastUsedAt:   &now,
		IsActive:     true,
	}
	if err := repo.Create(cred); err != nil {
		t.Fatalf("create rejected credential failed: %v", err)
	}

	reapplied, err := svc.Apply(1003)
	if err != nil {
		t.Fatalf("reapply failed: %v", err)
	}
	if reapplied.ID != cred.ID {
		t.Fatalf("expected to reuse credential id %d, got %d", cred.ID, reapplied.ID)
	}
	if reapplied.Status != constants.ApiCredentialStatusPendingReview {
		t.Fatalf("expected status %s, got %s", constants.ApiCredentialStatusPendingReview, reapplied.Status)
	}
	if reapplied.ApiKey == "" || reapplied.ApiKey == "old-key" {
		t.Fatalf("expected new api key, got %q", reapplied.ApiKey)
	}
	if reapplied.ApiSecret != "" {
		t.Fatalf("expected api secret cleared, got %q", reapplied.ApiSecret)
	}
	if reapplied.RejectReason != "" {
		t.Fatalf("expected reject reason cleared, got %q", reapplied.RejectReason)
	}
	if reapplied.ApprovedAt != nil || reapplied.LastUsedAt != nil {
		t.Fatal("expected approved_at and last_used_at cleared")
	}
	if reapplied.IsActive {
		t.Fatal("expected inactive credential after reapply")
	}
}

func TestApiCredentialServiceApplyBlocksPendingReview(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)

	cred := &apicredentialdomain.ApiCredential{
		UserID: 1004,
		Status: constants.ApiCredentialStatusPendingReview,
	}
	if err := repo.Create(cred); err != nil {
		t.Fatalf("create pending credential failed: %v", err)
	}

	_, err := svc.Apply(1004)
	if !errors.Is(err, apicredentialcontract.ErrPendingExist) {
		t.Fatalf("expected ErrPendingExist, got %v", err)
	}
}

func TestApiCredentialServiceApplyBlocksApprovedAndDisabled(t *testing.T) {
	cases := []struct {
		name   string
		userID uint
		status string
	}{
		{name: "approved", userID: 1005, status: constants.ApiCredentialStatusApproved},
		{name: "disabled", userID: 1006, status: constants.ApiCredentialStatusDisabled},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, _ := setupApiCredentialServiceTest(t)
			cred := &apicredentialdomain.ApiCredential{
				UserID: tc.userID,
				Status: tc.status,
			}
			if err := repo.Create(cred); err != nil {
				t.Fatalf("create credential failed: %v", err)
			}

			_, err := svc.Apply(tc.userID)
			if !errors.Is(err, apicredentialcontract.ErrExists) {
				t.Fatalf("expected ErrExists, got %v", err)
			}
		})
	}
}

// ACG 入站商户密钥是独立凭证：审核通过时生成 32 位 hex（适配 acg-faka 的 app_key 上限），
// 且与 dujiao-next 的 ApiSecret 不同；重新生成 ACG 密钥不影响 API Key/Secret。
func TestApiCredentialServiceAcgAppKeyLifecycle(t *testing.T) {
	svc, repo, _ := setupApiCredentialServiceTest(t)

	applied, err := svc.Apply(2001)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if len(applied.AcgAppKey) != 32 {
		t.Fatalf("expected 32-char acg app key after apply, got %q", applied.AcgAppKey)
	}

	approved, secret, err := svc.Approve(applied.ID)
	if err != nil {
		t.Fatalf("approve failed: %v", err)
	}
	if len(approved.AcgAppKey) != 32 {
		t.Fatalf("expected 32-char acg app key after approve, got %q", approved.AcgAppKey)
	}
	if approved.AcgAppKey == secret {
		t.Fatal("acg app key must be independent from api secret")
	}

	// 按 ACG 商户 ID（凭证 ID）可以查到凭证。
	byAcgID, err := repo.GetByAcgAppID(fmt.Sprintf("%d", approved.ID))
	if err != nil || byAcgID == nil || byAcgID.ID != approved.ID {
		t.Fatalf("GetByAcgAppID = (%v, %v), want credential %d", byAcgID, err, approved.ID)
	}
	if got, err := repo.GetByAcgAppID("not-a-number"); err != nil || got != nil {
		t.Fatalf("GetByAcgAppID(non-numeric) = (%v, %v), want (nil, nil)", got, err)
	}

	oldApiSecret := approved.ApiSecret
	oldAcgKey := approved.AcgAppKey
	newAcgKey, err := svc.RegenerateAcgByUserID(2001)
	if err != nil {
		t.Fatalf("regenerate acg key failed: %v", err)
	}
	if len(newAcgKey) != 32 || newAcgKey == oldAcgKey {
		t.Fatalf("expected new 32-char acg key, got %q (old %q)", newAcgKey, oldAcgKey)
	}
	stored, err := repo.GetByUserID(2001)
	if err != nil || stored == nil {
		t.Fatalf("reload credential failed: %v", err)
	}
	if stored.AcgAppKey != newAcgKey {
		t.Fatalf("stored acg key = %q, want %q", stored.AcgAppKey, newAcgKey)
	}
	if stored.ApiSecret != oldApiSecret || stored.ApiKey != approved.ApiKey {
		t.Fatal("regenerating the acg key must not touch api key/secret")
	}
	if secret != oldApiSecret {
		t.Fatalf("api secret mismatch: %q vs %q", secret, oldApiSecret)
	}
}
