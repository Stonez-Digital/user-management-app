package agent

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeProvider struct {
	result Assessment
	err    error
	input  SchoolRegistrationInput
}

func (p *fakeProvider) AssessSchoolRegistration(_ context.Context, input SchoolRegistrationInput) (Assessment, error) {
	p.input = input
	return p.result, p.err
}

func validAssessment() Assessment {
	return Assessment{
		Summary:           "The submitted profile is complete enough for administrator review.",
		Recommendation:   RecommendationReadyForAdminReview,
		RiskLevel:         RiskLevelLow,
		CompletenessScore: 100,
		Findings:          []Finding{},
	}
}

func validInput() SchoolRegistrationInput {
	return SchoolRegistrationInput{
		SchoolName: "Greenfield Academy", SchoolSlug: "greenfield-academy",
		ContactEmail: "office@example.test", Address: "12 School Road",
		City: "Makurdi", State: "Benue", SchoolType: "both",
		RequestedPlan: "trial", WebsiteURL: "https://example.test",
	}
}

func TestNewSchoolRegistrationAgentRequiresProvider(t *testing.T) {
	if _, err := NewSchoolRegistrationAgent(nil, time.Second); !errors.Is(err, ErrProviderNotConfigured) {
		t.Fatalf("expected ErrProviderNotConfigured, got %v", err)
	}
}

func TestSchoolRegistrationAgentPassesOnlyAllowListedSchoolProfile(t *testing.T) {
	provider := &fakeProvider{result: validAssessment()}
	agent, err := NewSchoolRegistrationAgent(provider, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	input := validInput()
	result, err := agent.Assess(context.Background(), input)
	if err != nil {
		t.Fatalf("Assess() error = %v", err)
	}
	if result.Recommendation != RecommendationReadyForAdminReview {
		t.Fatalf("unexpected recommendation: %q", result.Recommendation)
	}
	if provider.input != input {
		t.Fatalf("provider input mismatch: got %+v, want %+v", provider.input, input)
	}
}

func TestSchoolRegistrationAgentRejectsNilContext(t *testing.T) {
	agent, err := NewSchoolRegistrationAgent(&fakeProvider{result: validAssessment()}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Assess(nil, validInput()); err == nil {
		t.Fatal("expected nil context to be rejected")
	}
}

func TestSchoolRegistrationAgentRejectsOversizedInput(t *testing.T) {
	provider := &fakeProvider{result: validAssessment()}
	agent, err := NewSchoolRegistrationAgent(provider, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	input := validInput()
	input.SchoolName = string(make([]byte, 161))
	if _, err := agent.Assess(context.Background(), input); err == nil {
		t.Fatal("expected oversized school name to be rejected")
	}
	if provider.input.SchoolName != "" {
		t.Fatal("provider must not be called for invalid input")
	}
}

func TestSchoolRegistrationAgentRejectsApprovalLikeRecommendation(t *testing.T) {
	provider := &fakeProvider{result: validAssessment()}
	provider.result.Recommendation = Recommendation("approve_school")
	agent, err := NewSchoolRegistrationAgent(provider, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Assess(context.Background(), validInput()); !errors.Is(err, ErrInvalidAssessment) {
		t.Fatalf("expected ErrInvalidAssessment, got %v", err)
	}
}

func TestSchoolRegistrationAgentRejectsInvalidProviderOutput(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Assessment)
	}{
		{name: "invalid risk", mutate: func(a *Assessment) { a.RiskLevel = RiskLevel("critical") }},
		{name: "score out of range", mutate: func(a *Assessment) { a.CompletenessScore = 101 }},
		{name: "too many findings", mutate: func(a *Assessment) { a.Findings = make([]Finding, 21) }},
		{name: "empty finding message", mutate: func(a *Assessment) { a.Findings = []Finding{{Code: "missing_address", Severity: FindingSeverityMedium}} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := validAssessment()
			tt.mutate(&result)
			agent, err := NewSchoolRegistrationAgent(&fakeProvider{result: result}, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := agent.Assess(context.Background(), validInput()); !errors.Is(err, ErrInvalidAssessment) {
				t.Fatalf("expected ErrInvalidAssessment, got %v", err)
			}
		})
	}
}

func TestSchoolRegistrationAgentAppliesProviderTimeout(t *testing.T) {
	provider := &blockingProvider{}
	agent, err := NewSchoolRegistrationAgent(provider, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	_, err = agent.Assess(context.Background(), validInput())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline, got %v", err)
	}
}

type blockingProvider struct{}

func (*blockingProvider) AssessSchoolRegistration(ctx context.Context, _ SchoolRegistrationInput) (Assessment, error) {
	<-ctx.Done()
	return Assessment{}, ctx.Err()
}
