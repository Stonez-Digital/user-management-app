package models

import (
	"time"
	"github.com/google/uuid"
)

// SchoolRegistrationAssessment stores an append-only, non-authoritative assessment.
type SchoolRegistrationAssessment struct {
	ID uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	SchoolID uuid.UUID `gorm:"type:uuid;not null;index" json:"school_id"`
	AssessmentVersion string `gorm:"size:40;not null" json:"assessment_version"`
	Recommendation string `gorm:"size:40;not null;index" json:"recommendation"`
	RiskLevel string `gorm:"size:20;not null" json:"risk_level"`
	CompletenessScore int `gorm:"not null" json:"completeness_score"`
	Findings string `gorm:"type:text;not null" json:"findings"`
	CreatedAt time.Time `json:"created_at"`
}

func (SchoolRegistrationAssessment) TableName() string {
	return "school_registration_assessments"
}
