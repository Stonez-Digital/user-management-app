package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/onoja217/users-management-app/internal/models"
	"gorm.io/gorm"
)

const schoolRegistrationAssessmentVersion = "v1"

const (
	SchoolAssessmentReadyForAdminReview = "ready_for_admin_review"
	SchoolAssessmentNeedsInformation = "needs_information"
	SchoolAssessmentManualReview = "manual_review"
)

type SchoolAssessmentFinding struct {
	Code string `json:"code"`
	Severity string `json:"severity"`
	Message string `json:"message"`
}

// SchoolRegistrationAssessmentService performs deterministic checks only.
// It cannot approve, activate, or provision a school.
type SchoolRegistrationAssessmentService struct {
	db *gorm.DB
}

func NewSchoolRegistrationAssessmentService(db *gorm.DB) *SchoolRegistrationAssessmentService {
	return &SchoolRegistrationAssessmentService{db: db}
}

// Assess reads the submitted school profile and appends an assessment record.
// Administrator credentials and user records are never loaded or persisted.
func (s *SchoolRegistrationAssessmentService) Assess(ctx context.Context, schoolID uuid.UUID) (*models.SchoolRegistrationAssessment, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("school registration assessment database is not configured")
	}
	if schoolID == uuid.Nil {
		return nil, errors.New("school registration assessment requires a school ID")
	}

	var assessment models.SchoolRegistrationAssessment
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var school models.School
		if err := tx.First(&school, "id = ?", schoolID).Error; err != nil {
			return err
		}

		findings := make([]SchoolAssessmentFinding, 0)
		required := []struct { name, value string }{
			{"school_name", school.Name},
			{"school_slug", school.Slug},
			{"school_contact_email", school.ContactEmail},
			{"school_address", school.Address},
			{"school_city", school.City},
			{"school_state", school.State},
			{"school_type", school.SchoolType},
			{"requested_plan", school.RequestedPlan},
		}
		present := 0
		for _, field := range required {
			if strings.TrimSpace(field.value) == "" {
				findings = append(findings, SchoolAssessmentFinding{
					Code: "missing_" + field.name, Severity: "medium",
					Message: fmt.Sprintf("The %s field is missing.", strings.ReplaceAll(field.name, "_", " ")),
				})
				continue
			}
			present++
		}
		score := present * 100 / len(required)

		contactEmail := strings.ToLower(strings.TrimSpace(school.ContactEmail))
		if contactEmail != "" {
			parsed, err := mail.ParseAddress(contactEmail)
			if err != nil || !strings.EqualFold(parsed.Address, contactEmail) {
				findings = append(findings, SchoolAssessmentFinding{
					Code: "invalid_school_contact_email", Severity: "high",
					Message: "The school's contact email does not appear to be a valid email address.",
				})
			}
			var duplicateCount int64
			if err := tx.Model(&models.School{}).
				Where("id <> ? AND lower(trim(contact_email)) = ?", school.ID, contactEmail).
				Count(&duplicateCount).Error; err != nil {
				return fmt.Errorf("check duplicate school contact email: %w", err)
			}
			if duplicateCount > 0 {
				findings = append(findings, SchoolAssessmentFinding{
					Code: "duplicate_school_contact_email", Severity: "high",
					Message: "Another school record already uses this contact email; administrator review is required.",
				})
			}
		}

		website := strings.TrimSpace(school.WebsiteURL)
		if website != "" {
			parsed, err := url.ParseRequestURI(website)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				findings = append(findings, SchoolAssessmentFinding{
					Code: "invalid_school_website", Severity: "medium",
					Message: "The supplied website must be a valid HTTP or HTTPS URL.",
				})
			}
		}

		slug := strings.ToLower(strings.TrimSpace(school.Slug))
		if slug != "" {
			var duplicateCount int64
			if err := tx.Model(&models.School{}).
				Where("id <> ? AND lower(trim(slug)) = ?", school.ID, slug).
				Count(&duplicateCount).Error; err != nil {
				return fmt.Errorf("check duplicate school slug: %w", err)
			}
			if duplicateCount > 0 {
				findings = append(findings, SchoolAssessmentFinding{
					Code: "duplicate_school_slug", Severity: "high",
					Message: "Another school record already uses this subdomain; administrator review is required.",
				})
			}
		}

		recommendation, riskLevel := SchoolAssessmentReadyForAdminReview, "low"
		for _, finding := range findings {
			if finding.Severity == "high" {
				recommendation, riskLevel = SchoolAssessmentManualReview, "high"
				break
			}
		}
		if recommendation != SchoolAssessmentManualReview && len(findings) > 0 {
			recommendation, riskLevel = SchoolAssessmentNeedsInformation, "medium"
		}

		findingsJSON, err := json.Marshal(findings)
		if err != nil {
			return fmt.Errorf("encode school assessment findings: %w", err)
		}
		assessment = models.SchoolRegistrationAssessment{
			ID: uuid.New(), SchoolID: school.ID,
			AssessmentVersion: schoolRegistrationAssessmentVersion,
			Recommendation: recommendation, RiskLevel: riskLevel,
			CompletenessScore: score, Findings: string(findingsJSON),
		}
		if err := tx.Create(&assessment).Error; err != nil {
			return fmt.Errorf("store school registration assessment: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &assessment, nil
}
