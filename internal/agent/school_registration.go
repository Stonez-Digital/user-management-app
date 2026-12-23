package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrProviderNotConfigured = errors.New("school registration AI provider is not configured")
	ErrInvalidAssessment     = errors.New("school registration AI provider returned an invalid assessment")
)

// SchoolRegistrationInput is the allow-listed school profile sent to an AI provider.
// It intentionally excludes administrator names, email addresses, passwords, user IDs,
// authentication tokens, and all other account credentials.
type SchoolRegistrationInput struct {
	SchoolName     string
	SchoolSlug     string
	ContactEmail   string
	Address        string
	City           string
	State          string
	SchoolType     string
	RequestedPlan  string
	WebsiteURL     string
}

type FindingSeverity string

const (
	FindingSeverityLow    FindingSeverity = "low"
	FindingSeverityMedium FindingSeverity = "medium"
	FindingSeverityHigh   FindingSeverity = "high"
)

type Recommendation string

const (
	RecommendationReadyForAdminReview Recommendation = "ready_for_admin_review"
	RecommendationNeedsInformation    Recommendation = "needs_information"
	RecommendationManualReview        Recommendation = "manual_review"
)

type RiskLevel string

const (
	RiskLevelLow    RiskLevel = "low"
	RiskLevelMedium RiskLevel = "medium"
	RiskLevelHigh   RiskLevel = "high"
)

type Finding struct {
	Code     string          `json:"code"`
	Severity FindingSeverity `json:"severity"`
	Message  string          `json:"message"`
}

type Assessment struct {
	Summary            string         `json:"summary"`
	Recommendation    Recommendation `json:"recommendation"`
	RiskLevel          RiskLevel      `json:"risk_level"`
	CompletenessScore  int            `json:"completeness_score"`
	Findings           []Finding      `json:"findings"`
}

// Provider is the only model-vendor boundary. Implementations must return structured
// assessment data and must not perform application actions or access the database.
type Provider interface {
	AssessSchoolRegistration(context.Context, SchoolRegistrationInput) (Assessment, error)
}

// SchoolRegistrationAgent validates inputs and provider output. It has no database,
// HTTP, filesystem, approval, provisioning, or user-management capabilities.
type SchoolRegistrationAgent struct {
	provider Provider
	timeout  time.Duration
}

func NewSchoolRegistrationAgent(provider Provider, timeout time.Duration) (*SchoolRegistrationAgent, error) {
	if provider == nil {
		return nil, ErrProviderNotConfigured
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &SchoolRegistrationAgent{provider: provider, timeout: timeout}, nil
}

func (a *SchoolRegistrationAgent) Assess(ctx context.Context, input SchoolRegistrationInput) (Assessment, error) {
	if a == nil || a.provider == nil {
		return Assessment{}, ErrProviderNotConfigured
	}
	if ctx == nil {
		return Assessment{}, errors.New("school registration agent requires a context")
	}
	if err := validateInput(input); err != nil {
		return Assessment{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	result, err := a.provider.AssessSchoolRegistration(callCtx, input)
	if err != nil {
		return Assessment{}, fmt.Errorf("assess school registration: %w", err)
	}
	if err := validateAssessment(result); err != nil {
		return Assessment{}, err
	}
	return result, nil
}

func validateInput(input SchoolRegistrationInput) error {
	fields := []struct {
		name  string
		value string
		max   int
	}{
		{"school name", input.SchoolName, 160},
		{"school slug", input.SchoolSlug, 180},
		{"contact email", input.ContactEmail, 255},
		{"address", input.Address, 300},
		{"city", input.City, 100},
		{"state", input.State, 100},
		{"school type", input.SchoolType, 30},
		{"requested plan", input.RequestedPlan, 30},
		{"website URL", input.WebsiteURL, 500},
	}
	for _, field := range fields {
		if len(field.value) > field.max {
			return fmt.Errorf("school registration %s exceeds %d characters", field.name, field.max)
		}
		if strings.IndexByte(field.value, 0) >= 0 {
			return fmt.Errorf("school registration %s contains an invalid character", field.name)
		}
	}
	return nil
}

func validateAssessment(result Assessment) error {
	if result.Recommendation != RecommendationReadyForAdminReview &&
		result.Recommendation != RecommendationNeedsInformation &&
		result.Recommendation != RecommendationManualReview {
		return fmt.Errorf("%w: unsupported recommendation", ErrInvalidAssessment)
	}
	if result.RiskLevel != RiskLevelLow && result.RiskLevel != RiskLevelMedium && result.RiskLevel != RiskLevelHigh {
		return fmt.Errorf("%w: unsupported risk level", ErrInvalidAssessment)
	}
	if result.CompletenessScore < 0 || result.CompletenessScore > 100 {
		return fmt.Errorf("%w: completeness score must be between 0 and 100", ErrInvalidAssessment)
	}
	if len(result.Summary) > 1000 {
		return fmt.Errorf("%w: summary exceeds 1000 characters", ErrInvalidAssessment)
	}
	if len(result.Findings) > 20 {
		return fmt.Errorf("%w: too many findings", ErrInvalidAssessment)
	}
	for _, finding := range result.Findings {
		if strings.TrimSpace(finding.Code) == "" || len(finding.Code) > 80 {
			return fmt.Errorf("%w: finding code is missing or too long", ErrInvalidAssessment)
		}
		if finding.Severity != FindingSeverityLow && finding.Severity != FindingSeverityMedium && finding.Severity != FindingSeverityHigh {
			return fmt.Errorf("%w: unsupported finding severity", ErrInvalidAssessment)
		}
		if strings.TrimSpace(finding.Message) == "" || len(finding.Message) > 500 {
			return fmt.Errorf("%w: finding message is missing or too long", ErrInvalidAssessment)
		}
	}
	return nil
}
