package database

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/onoja217/users-management-app/internal/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresSchoolRegistrationAssessmentRLSAndAppendOnly(t *testing.T) {
	rawDSN := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if rawDSN == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	admin, err := gorm.Open(postgres.Open(rawDSN), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adminSQL.Close() })

	if err := Migrate(admin); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	var flags struct {
		RLSEnabled bool
		RLSForced  bool
	}
	if err := admin.Raw(`
		SELECT c.relrowsecurity AS rls_enabled, c.relforcerowsecurity AS rls_forced
		FROM pg_class c
		WHERE c.oid = 'public.school_registration_assessments'::regclass
	`).Scan(&flags).Error; err != nil {
		t.Fatal(err)
	}
	if !flags.RLSEnabled || !flags.RLSForced {
		t.Fatalf("assessment table must ENABLE and FORCE RLS: %+v", flags)
	}

	var policyCount int64
	if err := admin.Raw(`
		SELECT COUNT(*) FROM pg_policies
		WHERE schemaname = 'public'
		  AND tablename = 'school_registration_assessments'
		  AND policyname = 'school_registration_assessments_tenant_isolation'
		  AND qual LIKE '%app.current_school_id%'
		  AND with_check LIKE '%app.current_school_id%'
	`).Scan(&policyCount).Error; err != nil {
		t.Fatal(err)
	}
	if policyCount != 1 {
		t.Fatalf("expected one tenant-scoped USING/WITH CHECK policy, found %d", policyCount)
	}

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	role := "assessment_rls_" + suffix
	password := strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec(fmt.Sprintf(
		"CREATE ROLE \"%s\" LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS",
		role, password,
	)).Error; err != nil {
		t.Fatalf("create restricted assessment test role: %v", err)
	}
	t.Cleanup(func() {
		_ = admin.Exec(fmt.Sprintf("DROP OWNED BY \"%s\"", role)).Error
		_ = admin.Exec(fmt.Sprintf("DROP ROLE IF EXISTS \"%s\"", role)).Error
	})
	if err := admin.Exec(fmt.Sprintf("GRANT USAGE ON SCHEMA public TO \"%s\"", role)).Error; err != nil {
		t.Fatal(err)
	}
	if err := admin.Exec(fmt.Sprintf(
		"GRANT SELECT, INSERT, UPDATE, DELETE, TRUNCATE ON TABLE school_registration_assessments TO \"%s\"",
		role,
	)).Error; err != nil {
		t.Fatal(err)
	}

	first := models.School{
		ID: uuid.New(), Name: "Assessment RLS A " + suffix,
		Code: "ASSESSMENT-A-" + suffix, Status: models.SchoolStatusActive,
	}
	second := models.School{
		ID: uuid.New(), Name: "Assessment RLS B " + suffix,
		Code: "ASSESSMENT-B-" + suffix, Status: models.SchoolStatusActive,
	}
	if err := admin.Create(&first).Error; err != nil {
		t.Fatalf("create school A fixture: %v", err)
	}
	if err := admin.Create(&second).Error; err != nil {
		t.Fatalf("create school B fixture: %v", err)
	}

	makeAssessment := func(schoolID uuid.UUID) models.SchoolRegistrationAssessment {
		return models.SchoolRegistrationAssessment{
			ID: uuid.New(), SchoolID: schoolID, AssessmentVersion: "test-v1",
			Recommendation: "manual_review", RiskLevel: "medium",
			CompletenessScore: 50, Findings: "[]",
		}
	}
	rowA, rowB := makeAssessment(first.ID), makeAssessment(second.ID)
	for _, fixture := range []struct {
		schoolID uuid.UUID
		row      models.SchoolRegistrationAssessment
	}{{first.ID, rowA}, {second.ID, rowB}} {
		if err := admin.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT set_config('app.current_school_id', ?, true)", fixture.schoolID.String()).Error; err != nil {
				return err
			}
			return tx.Create(&fixture.row).Error
		}).Error; err != nil {
			t.Fatalf("seed assessment fixture for school %s: %v", fixture.schoolID, err)
		}
	}

	parsed, err := url.Parse(rawDSN)
	if err != nil || parsed.Scheme == "" {
		t.Fatalf("TEST_DATABASE_URL must be a PostgreSQL URL: %v", err)
	}
	parsed.User = url.UserPassword(role, password)
	restricted, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect as restricted NOBYPASSRLS role: %v", err)
	}
	restrictedSQL, err := restricted.DB()
	if err != nil {
		t.Fatal(err)
	}
	restrictedSQL.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = restrictedSQL.Close() })

	var roleFlags struct {
		Superuser bool
		BypassRLS bool
	}
	if err := restricted.Raw(`
		SELECT rolsuper AS superuser, rolbypassrls AS bypass_rls
		FROM pg_roles WHERE rolname = current_user
	`).Scan(&roleFlags).Error; err != nil {
		t.Fatal(err)
	}
	if roleFlags.Superuser || roleFlags.BypassRLS {
		t.Fatalf("test role must not bypass RLS: superuser=%t bypassrls=%t", roleFlags.Superuser, roleFlags.BypassRLS)
	}

	withSchool := func(schoolID uuid.UUID, fn func(*gorm.DB) error) error {
		return restricted.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT set_config('app.current_school_id', ?, true)", schoolID.String()).Error; err != nil {
				return err
			}
			return fn(tx)
		}).Error
	}
	expectDenied := func(tx *gorm.DB, name string, operation func(*gorm.DB) error) error {
		return tx.Transaction(func(savepoint *gorm.DB) error {
			if err := operation(savepoint); err == nil {
				return fmt.Errorf("%s unexpectedly succeeded", name)
			}
			return nil
		}).Error
	}

	if err := withSchool(first.ID, func(tx *gorm.DB) error {
		var visible []models.SchoolRegistrationAssessment
		if err := tx.Find(&visible).Error; err != nil {
			return err
		}
		if len(visible) != 1 || visible[0].ID != rowA.ID {
			return fmt.Errorf("school A must see only its own assessment; got %+v", visible)
		}

		var crossSchool []models.SchoolRegistrationAssessment
		if err := tx.Where("school_id = ?", second.ID).Find(&crossSchool).Error; err != nil {
			return err
		}
		if len(crossSchool) != 0 {
			return fmt.Errorf("school A can see school B assessments: %+v", crossSchool)
		}

		if err := expectDenied(tx, "cross-school insert", func(sp *gorm.DB) error {
			return sp.Create(&models.SchoolRegistrationAssessment{
				ID: uuid.New(), SchoolID: second.ID, AssessmentVersion: "test-v1",
				Recommendation: "manual_review", RiskLevel: "medium",
				CompletenessScore: 50, Findings: "[]",
			}).Error
		}); err != nil {
			return err
		}
		if err := expectDenied(tx, "assessment update", func(sp *gorm.DB) error {
			return sp.Model(&models.SchoolRegistrationAssessment{}).
				Where("id = ?", rowA.ID).Update("risk_level", "high").Error
		}); err != nil {
			return err
		}
		if err := expectDenied(tx, "assessment delete", func(sp *gorm.DB) error {
			return sp.Where("id = ?", rowA.ID).Delete(&models.SchoolRegistrationAssessment{}).Error
		}); err != nil {
			return err
		}
		if err := expectDenied(tx, "assessment truncate", func(sp *gorm.DB) error {
			return sp.Exec("TRUNCATE TABLE school_registration_assessments").Error
		}); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("school A isolation/immutability checks failed: %v", err)
	}

	if err := withSchool(second.ID, func(tx *gorm.DB) error {
		var visible []models.SchoolRegistrationAssessment
		if err := tx.Find(&visible).Error; err != nil {
			return err
		}
		if len(visible) != 1 || visible[0].ID != rowB.ID {
			return fmt.Errorf("school B must see only its own assessment; got %+v", visible)
		}
		return nil
	}); err != nil {
		t.Fatalf("school B isolation check failed: %v", err)
	}

	var functionExists bool
	if err := admin.Raw(`
		SELECT EXISTS (
			SELECT 1 FROM pg_proc p
			JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = 'public'
			  AND p.proname = 'reject_school_registration_assessment_mutation'
		)
	`).Scan(&functionExists).Error; err != nil {
		t.Fatal(err)
	}
	if !functionExists {
		t.Fatal("append-only mutation trigger function is missing")
	}
}
