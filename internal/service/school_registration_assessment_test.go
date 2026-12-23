package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/onoja217/users-management-app/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func schoolAssessmentTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatalf("open sqlite test database: %v", err) }
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sqlite test database: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.School{}, &models.SchoolRegistrationAssessment{}); err != nil {
		t.Fatalf("migrate assessment test database: %v", err)
	}
	return db
}

func TestSchoolRegistrationAssessmentReadyForAdminReview(t *testing.T) {
	db := schoolAssessmentTestDB(t)
	school := models.School{
		ID: uuid.New(), Name: "Greenfield Academy", Code: "GREENFIELD-1",
		Slug: "greenfield-academy", ContactEmail: "office@greenfield.test",
		Address: "12 School Road", City: "Makurdi", State: "Benue",
		SchoolType: "both", RequestedPlan: "trial", Status: models.SchoolStatusPending,
	}
	if err := db.Create(&school).Error; err != nil { t.Fatal(err) }
	result, err := NewSchoolRegistrationAssessmentService(db).Assess(context.Background(), school.ID)
	if err != nil { t.Fatalf("assess school: %v", err) }
	if result.Recommendation != SchoolAssessmentReadyForAdminReview {
		t.Fatalf("expected ready for admin review, got %q (%s)", result.Recommendation, result.Findings)
	}
	if result.RiskLevel != "low" || result.CompletenessScore != 100 {
		t.Fatalf("unexpected assessment: %+v", result)
	}
	var unchanged models.School
	if err := db.First(&unchanged, "id = ?", school.ID).Error; err != nil { t.Fatal(err) }
	if unchanged.Status != models.SchoolStatusPending {
		t.Fatal("assessment must not activate or otherwise change the school")
	}
}

func TestSchoolRegistrationAssessmentFlagsMissingInformation(t *testing.T) {
	db := schoolAssessmentTestDB(t)
	school := models.School{ID: uuid.New(), Name: "Incomplete Academy", Code: "INCOMPLETE", Status: models.SchoolStatusPending}
	if err := db.Create(&school).Error; err != nil { t.Fatal(err) }
	result, err := NewSchoolRegistrationAssessmentService(db).Assess(context.Background(), school.ID)
	if err != nil { t.Fatalf("assess school: %v", err) }
	if result.Recommendation != SchoolAssessmentNeedsInformation || result.RiskLevel != "medium" {
		t.Fatalf("expected missing-information recommendation, got %+v", result)
	}
	var findings []SchoolAssessmentFinding
	if err := json.Unmarshal([]byte(result.Findings), &findings); err != nil { t.Fatal(err) }
	if len(findings) != 7 { t.Fatalf("expected 7 missing required-field findings, got %d", len(findings)) }
}

func TestSchoolRegistrationAssessmentFlagsDuplicateContactEmail(t *testing.T) {
	db := schoolAssessmentTestDB(t)
	existing := models.School{ID: uuid.New(), Name: "Existing Academy", Code: "EXISTING", Slug: "existing-academy", ContactEmail: "office@shared.test"}
	candidate := models.School{
		ID: uuid.New(), Name: "New Academy", Code: "NEW", Slug: "new-academy",
		ContactEmail: "OFFICE@SHARED.TEST", Address: "1 New Road", City: "Makurdi",
		State: "Benue", SchoolType: "both", RequestedPlan: "trial", Status: models.SchoolStatusPending,
	}
	if err := db.Create(&existing).Error; err != nil { t.Fatal(err) }
	if err := db.Create(&candidate).Error; err != nil { t.Fatal(err) }
	result, err := NewSchoolRegistrationAssessmentService(db).Assess(context.Background(), candidate.ID)
	if err != nil { t.Fatalf("assess school: %v", err) }
	if result.Recommendation != SchoolAssessmentManualReview || result.RiskLevel != "high" {
		t.Fatalf("expected duplicate to require manual review, got %+v", result)
	}
}
