package admin

import (
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/review"
)

type examRequest struct {
	Code               string `json:"code" form:"code"`
	Title              string `json:"title" form:"title"`
	Subject            string `json:"subject" form:"subject"`
	SubtopicPromptFile string `json:"subtopic_prompt_file" form:"subtopic_prompt_file"`
	TheoryPromptFile   string `json:"theory_prompt_file" form:"theory_prompt_file"`
	TargetGrade        *int   `json:"target_grade" form:"target_grade"`
}

func (r examRequest) input() content.ExamInput {
	return content.ExamInput{
		Code:               r.Code,
		Title:              r.Title,
		Subject:            r.Subject,
		SubtopicPromptFile: r.SubtopicPromptFile,
		TheoryPromptFile:   r.TheoryPromptFile,
		TargetGrade:        r.TargetGrade,
	}
}

type examYearRequest struct {
	ExamID          string `json:"exam_id" form:"exam_id"`
	Year            int    `json:"year" form:"year"`
	DurationMinutes int    `json:"duration_minutes" form:"duration_minutes"`
}

type kimNumberRequest struct {
	ExamYearID      string `json:"exam_year_id" form:"exam_year_id"`
	Number          int    `json:"number" form:"number"`
	Part            int    `json:"part" form:"part"`
	AnswerType      string `json:"answer_type" form:"answer_type"`
	MaxPrimaryScore int    `json:"max_primary_score" form:"max_primary_score"`
	Title           string `json:"title" form:"title"`
	Description     string `json:"description" form:"description"`
}

type kimNumberDescriptionRequest struct {
	Description string `json:"description"`
}

type kimTopicRequest struct {
	TopicID string  `json:"topic_id"`
	Weight  float64 `json:"weight"`
}

type kimTopicsRequest struct {
	Topics []kimTopicRequest `json:"topics"`
}

type topicRequest struct {
	ExamID                        string          `json:"exam_id" form:"exam_id"`
	ParentID                      *string         `json:"parent_id" form:"parent_id"`
	Code                          string          `json:"code" form:"code"`
	Title                         string          `json:"title" form:"title"`
	OrderIndex                    int             `json:"order_index" form:"order_index"`
	Description                   string          `json:"description" form:"description"`
	TargetGrade                   *int            `json:"target_grade"`
	IntroducedInGrade             *int            `json:"introduced_in_grade"`
	RecommendedGrades             []int           `json:"recommended_grades"`
	Content                       json.RawMessage `json:"content"`
	LearningOutcomes              json.RawMessage `json:"learning_outcomes"`
	OgeSignificance               json.RawMessage `json:"oge_significance"`
	OgeRelevance                  json.RawMessage `json:"oge_relevance"`
	MethodologicalRecommendations json.RawMessage `json:"methodological_recommendations"`
}

type theoryRequest struct {
	TopicID   string `json:"topic_id" form:"topic_id"`
	ContentMD string `json:"content_md" form:"content_md"`
}

type theoryIllustrationRequest struct {
	Index            *int    `json:"index"`
	SourceDrawingID  *string `json:"source_drawing_id"`
	Kind             string  `json:"kind"`
	Caption          string  `json:"caption"`
	Brief            string  `json:"brief"`
	ReplaceDrawingID *string `json:"replace_drawing_id"`
}

type theoryIllustrationConfirmRequest struct {
	Index           *int    `json:"index"`
	SourceDrawingID *string `json:"source_drawing_id"`
	DrawingID       string  `json:"drawing_id"`
}

type theoryIllustrationGenerateResponse struct {
	DrawingID uuid.UUID `json:"drawing_id"`
	URL       string    `json:"url"`
	Kind      string    `json:"kind"`
	Caption   string    `json:"caption"`
}

type theoryIllustrationItem struct {
	Index   int    `json:"index"`
	Kind    string `json:"kind"`
	Caption string `json:"caption"`
	Brief   string `json:"brief"`
}

type subtopicApplyRequest struct {
	Answer string `json:"answer"`
}

type subtopicPromptResponse struct {
	PromptFile string `json:"prompt_file"`
	Prompt     string `json:"prompt"`
}

type subtopicGenerationResponse struct {
	Model  string `json:"model"`
	Answer string `json:"answer"`
}

type subtopicApplyResponse struct {
	Created          int `json:"created"`
	Updated          int `json:"updated"`
	Deleted          int `json:"deleted"`
	ReleasedKimLinks int `json:"released_kim_links"`
	ReleasedKesLinks int `json:"released_kes_links"`
	ReleasedLinks    int `json:"released_links"`
}

type theoryPromptResponse struct {
	PromptFile string `json:"prompt_file"`
	Prompt     string `json:"prompt"`
}

type theoryGenerationResponse struct {
	Model  string `json:"model"`
	Answer string `json:"answer"`
}

type taskAIFillStartRequest struct {
	TaskID      string `json:"id"`
	ExamYearID  string `json:"exam_year_id"`
	KimNumberID string `json:"kim_number_id"`
	TopicID     string `json:"topic_id"`
	Status      string `json:"status"`
	Query       string `json:"query"`
	Limit       int    `json:"limit"`
}

type taskAIFillStatsResponse struct {
	TopicMissing         int `json:"topic_missing"`
	SolutionMissing      int `json:"solution_missing"`
	AnswerMissing        int `json:"answer_missing"`
	IllustrationsMissing int `json:"illustrations_missing"`
	All                  int `json:"all"`
}

type taskAIFillStatusResponse struct {
	Run     *taskAIFillRunResponse  `json:"run"`
	Log     []taskAIFillLogResponse `json:"log"`
	LastSeq int64                   `json:"last_seq"`
}

type taskAIFillRunResponse struct {
	Status     string                     `json:"status"`
	Error      string                     `json:"error"`
	Limit      int                        `json:"limit"`
	StartedAt  time.Time                  `json:"started_at"`
	UpdatedAt  time.Time                  `json:"updated_at"`
	FinishedAt *time.Time                 `json:"finished_at"`
	Counts     taskAIFillCountsResponse   `json:"counts"`
	Current    *taskAIFillCurrentResponse `json:"current_task"`
}

type taskAIFillCountsResponse struct {
	Total     int `json:"total"`
	Processed int `json:"processed"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Skipped   int `json:"skipped"`
}

type taskAIFillCurrentResponse struct {
	TaskID    uuid.UUID `json:"task_id"`
	Statement string    `json:"statement"`
}

type taskAIFillLogResponse struct {
	Seq       int64      `json:"seq"`
	At        time.Time  `json:"at"`
	Kind      string     `json:"kind"`
	TaskID    *uuid.UUID `json:"task_id"`
	TaskLabel string     `json:"task_label"`
	Message   string     `json:"message"`
}

type subtopicsTheoryStartRequest struct {
	Regenerate bool `json:"regenerate"`
}

type subtopicsTheoryStatusResponse struct {
	TopicID   uuid.UUID                      `json:"topic_id"`
	Subtopics []subtopicTheoryStateResponse  `json:"subtopics"`
	Summary   subtopicsTheorySummaryResponse `json:"summary"`
	Run       *theoryBatchRunResponse        `json:"run"`
}

type subtopicTheoryStateResponse struct {
	TopicID    uuid.UUID `json:"topic_id"`
	Title      string    `json:"title"`
	Code       string    `json:"code"`
	OrderIndex int       `json:"order_index"`
	HasTheory  bool      `json:"has_theory"`
}

type subtopicsTheorySummaryResponse struct {
	Total         int `json:"total"`
	WithTheory    int `json:"with_theory"`
	WithoutTheory int `json:"without_theory"`
}

type theoryBatchRunResponse struct {
	Status    string                    `json:"status"`
	Error     string                    `json:"error"`
	StartedAt time.Time                 `json:"started_at"`
	UpdatedAt time.Time                 `json:"updated_at"`
	Counts    theoryBatchCountsResponse `json:"counts"`
	Items     []theoryBatchItemResponse `json:"items"`
}

type theoryBatchCountsResponse struct {
	Total   int `json:"total"`
	Pending int `json:"pending"`
	Running int `json:"running"`
	Done    int `json:"done"`
	Skipped int `json:"skipped"`
	Errors  int `json:"errors"`
}

type theoryBatchItemResponse struct {
	TopicID    uuid.UUID  `json:"topic_id"`
	Title      string     `json:"title"`
	Code       string     `json:"code"`
	OrderIndex int        `json:"order_index"`
	Status     string     `json:"status"`
	Error      string     `json:"error"`
	VersionID  *uuid.UUID `json:"version_id"`
}

type kimTopicTransferRequest struct {
	TopicID string               `json:"topic_id"`
	Weights []kimTopicWeightItem `json:"weights"`
}

type kimTopicWeightItem struct {
	TopicID string  `json:"topic_id"`
	Weight  float64 `json:"weight"`
}

type reassignTasksRequest struct {
	ExamYearID    *string `json:"exam_year_id"`
	KimNumberID   *string `json:"kim_number_id"`
	TopicID       *string `json:"topic_id"`
	Status        *string `json:"status"`
	Query         string  `json:"query"`
	TargetTopicID string  `json:"target_topic_id"`
}

type reassignTaskRejectionResponse struct {
	TaskID uuid.UUID `json:"task_id"`
	Reason string    `json:"reason"`
}

type reassignTasksResponse struct {
	Updated  int                             `json:"updated"`
	Skipped  int                             `json:"skipped"`
	Rejected []reassignTaskRejectionResponse `json:"rejected"`
}

type taskTopicRequest struct {
	TopicID string `json:"topic_id"`
}

type taskTopicFormRequest struct {
	ExamYearID          string   `json:"exam_year_id"`
	KimNumberID         string   `json:"kim_number_id"`
	AnswerKind          string   `json:"answer_kind"`
	StatementMD         string   `json:"statement_md"`
	Options             []string `json:"options"`
	AnswerDisplay       string   `json:"answer_display"`
	ReferenceSolutionMD string   `json:"reference_solution_md"`
}

type taskSolutionRequest struct {
	ExamYearID    string              `json:"exam_year_id"`
	KimNumberID   string              `json:"kim_number_id"`
	TopicID       *string             `json:"topic_id"`
	Difficulty    string              `json:"difficulty"`
	StatementMD   string              `json:"statement_md"`
	AnswerSpec    json.RawMessage     `json:"answer_spec"`
	AnswerDisplay string              `json:"answer_display"`
	Options       []taskOptionRequest `json:"options"`
}

type taskSolutionResponse struct {
	Answer  string `json:"answer,omitempty"`
	Content string `json:"content"`
	Model   string `json:"model,omitempty"`
}

type taskSolutionIllustrationRequest struct {
	Kind             string  `json:"kind"`
	Caption          string  `json:"caption"`
	Brief            string  `json:"brief"`
	ReplaceDrawingID *string `json:"replace_drawing_id"`
}

type taskSolutionIllustrationConfirmRequest struct {
	ContentMD       string  `json:"content_md"`
	Index           *int    `json:"index"`
	SourceDrawingID *string `json:"source_drawing_id"`
	DrawingID       string  `json:"drawing_id"`
}

type taskSolutionIllustrationConfirmResponse struct {
	ContentMD string `json:"content_md"`
}

type determineTaskTopicResponse struct {
	TopicID     uuid.UUID  `json:"topic_id"`
	Code        string     `json:"code"`
	Title       string     `json:"title"`
	Model       string     `json:"model"`
	KimNumberID *uuid.UUID `json:"kim_number_id,omitempty"`
	KimNumber   int        `json:"kim_number,omitempty"`
}

type taskRequest struct {
	ExamYearID          string              `json:"exam_year_id" form:"exam_year_id"`
	KimNumberID         string              `json:"kim_number_id" form:"kim_number_id"`
	TopicID             *string             `json:"topic_id" form:"topic_id"`
	Difficulty          string              `json:"difficulty" form:"difficulty"`
	StatementMD         string              `json:"statement_md" form:"statement_md"`
	AnswerSpec          json.RawMessage     `json:"answer_spec"`
	AnswerDisplay       string              `json:"answer_display" form:"answer_display"`
	ReferenceSolutionMD string              `json:"reference_solution_md" form:"reference_solution_md"`
	Source              string              `json:"source" form:"source"`
	SourceRef           string              `json:"source_ref" form:"source_ref"`
	Options             []taskOptionRequest `json:"options"`
}

type taskOptionRequest struct {
	ID        string `json:"id"`
	Position  int    `json:"position"`
	ContentMD string `json:"content_md"`
	IsCorrect bool   `json:"is_correct"`
}

type importItemRequest struct {
	ExamYearID          string              `json:"exam_year_id"`
	KimNumberID         string              `json:"kim_number_id"`
	TopicID             *string             `json:"topic_id"`
	Difficulty          string              `json:"difficulty"`
	StatementMD         string              `json:"statement_md"`
	AnswerSpec          json.RawMessage     `json:"answer_spec"`
	AnswerDisplay       string              `json:"answer_display"`
	ReferenceSolutionMD string              `json:"reference_solution_md"`
	Source              string              `json:"source"`
	SourceRef           string              `json:"source_ref"`
	Options             []taskOptionRequest `json:"options"`
}

type importRequest struct {
	Items []importItemRequest `json:"items"`
}

type variantTaskRequest struct {
	TaskID string `json:"task_id"`
	Points int    `json:"points"`
}

type variantRequest struct {
	ExamYearID      string               `json:"exam_year_id"`
	Title           string               `json:"title"`
	Kind            string               `json:"kind"`
	DurationMinutes int                  `json:"duration_minutes"`
	Tasks           []variantTaskRequest `json:"tasks"`
}

type generationRuleRequest struct {
	KimNumberID string  `json:"kim_number_id"`
	Count       int     `json:"count"`
	Difficulty  *string `json:"difficulty"`
	TopicID     *string `json:"topic_id"`
}

type generateVariantRequest struct {
	ExamYearID      string                  `json:"exam_year_id"`
	Title           string                  `json:"title"`
	Kind            string                  `json:"kind"`
	DurationMinutes int                     `json:"duration_minutes"`
	Rules           []generationRuleRequest `json:"rules"`
}

type generateFullMockVariantRequest struct {
	ExamYearID string `json:"exam_year_id"`
	Title      string `json:"title"`
}

type rubricRequest struct {
	KimNumberID string                    `json:"kim_number_id"`
	ExamYearID  string                    `json:"exam_year_id"`
	Criteria    []content.RubricCriterion `json:"criteria"`
}

type rubricUpdateRequest struct {
	Criteria []content.RubricCriterion `json:"criteria"`
}

type scoreScaleEntryRequest struct {
	PrimaryScore int  `json:"primary_score"`
	TestScore    int  `json:"test_score"`
	Grade        *int `json:"grade"`
	MinThreshold *int `json:"min_threshold"`
}

type scoreScaleRequest struct {
	Entries []scoreScaleEntryRequest `json:"entries"`
}

type userPatchRequest struct {
	Role   *string `json:"role"`
	Status *string `json:"status"`
}

type examResponse struct {
	ID                 uuid.UUID `json:"id"`
	Code               string    `json:"code"`
	Title              string    `json:"title"`
	Subject            string    `json:"subject"`
	Status             string    `json:"status"`
	SubtopicPromptFile string    `json:"subtopic_prompt_file"`
	TheoryPromptFile   string    `json:"theory_prompt_file"`
	TargetGrade        *int      `json:"target_grade"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type examYearResponse struct {
	ID              uuid.UUID `json:"id"`
	ExamID          uuid.UUID `json:"exam_id"`
	Year            int       `json:"year"`
	DurationMinutes int       `json:"duration_minutes"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type kimNumberResponse struct {
	ID              uuid.UUID              `json:"id"`
	ExamYearID      uuid.UUID              `json:"exam_year_id"`
	Number          int                    `json:"number"`
	Part            int                    `json:"part"`
	AnswerType      string                 `json:"answer_type"`
	MaxPrimaryScore int                    `json:"max_primary_score"`
	Title           string                 `json:"title"`
	Description     string                 `json:"description"`
	TopicLinks      []kimTopicLinkResponse `json:"topic_links"`
	FopCodes        []kimFopCodeResponse   `json:"fop_codes"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
}

type kimTopicLinkResponse struct {
	TopicID     uuid.UUID `json:"topic_id"`
	Code        string    `json:"code"`
	TheoryState string    `json:"theory_state"`
}

type kimFopCodeResponse struct {
	Code      string                        `json:"code"`
	Title     string                        `json:"title"`
	Hierarchy []kimFopHierarchyNodeResponse `json:"hierarchy"`
}

type kimFopHierarchyNodeResponse struct {
	ID         uuid.UUID              `json:"id"`
	NodeType   string                 `json:"node_type"`
	Code       string                 `json:"code"`
	Heading    string                 `json:"heading"`
	Title      string                 `json:"title"`
	Text       string                 `json:"text"`
	Caption    string                 `json:"caption"`
	Depth      int                    `json:"depth"`
	IsTarget   bool                   `json:"is_target"`
	IsLeaf     bool                   `json:"is_leaf"`
	TopicLinks []kimTopicLinkResponse `json:"topic_links"`
}

type kimTopicResponse struct {
	TopicID uuid.UUID `json:"topic_id"`
	Weight  float64   `json:"weight"`
}

type kimTopicsFromFopResponse struct {
	Items    []kimTopicResponse `json:"items"`
	Added    int                `json:"added"`
	Existing int                `json:"existing"`
}

type topicResponse struct {
	ID                            uuid.UUID       `json:"id"`
	ExamID                        uuid.UUID       `json:"exam_id"`
	ParentID                      *uuid.UUID      `json:"parent_id"`
	Code                          string          `json:"code"`
	Title                         string          `json:"title"`
	OrderIndex                    int             `json:"order_index"`
	NodeType                      string          `json:"node_type"`
	Description                   string          `json:"description"`
	TargetGrade                   *int            `json:"target_grade"`
	IntroducedInGrade             *int            `json:"introduced_in_grade"`
	RecommendedGrades             []int           `json:"recommended_grades"`
	Content                       json.RawMessage `json:"content"`
	LearningOutcomes              json.RawMessage `json:"learning_outcomes"`
	OgeSignificance               json.RawMessage `json:"oge_significance"`
	OgeRelevance                  json.RawMessage `json:"oge_relevance"`
	MethodologicalRecommendations json.RawMessage `json:"methodological_recommendations"`
	HasTheory                     bool            `json:"has_theory"`
	CreatedAt                     time.Time       `json:"created_at"`
	UpdatedAt                     time.Time       `json:"updated_at"`
}

type theoryResponse struct {
	ID            uuid.UUID                `json:"id"`
	TopicID       uuid.UUID                `json:"topic_id"`
	ContentMD     string                   `json:"content_md"`
	Version       int                      `json:"version"`
	Status        string                   `json:"status"`
	UpdatedBy     *uuid.UUID               `json:"updated_by"`
	CreatedAt     time.Time                `json:"created_at"`
	UpdatedAt     time.Time                `json:"updated_at"`
	Illustrations []theoryIllustrationItem `json:"illustrations"`
}

type theoryIllustrationResponse struct {
	theoryResponse
	Remaining int `json:"remaining"`
}

type taskResponse struct {
	ID                  uuid.UUID            `json:"id"`
	ExamYearID          uuid.UUID            `json:"exam_year_id"`
	KimNumberID         uuid.UUID            `json:"kim_number_id"`
	TopicID             *uuid.UUID           `json:"topic_id"`
	Difficulty          string               `json:"difficulty"`
	StatementMD         string               `json:"statement_md"`
	AnswerSpec          json.RawMessage      `json:"answer_spec"`
	AnswerDisplay       string               `json:"answer_display"`
	ReferenceSolutionMD string               `json:"reference_solution_md"`
	Source              string               `json:"source"`
	SourceRef           string               `json:"source_ref"`
	ExternalID          string               `json:"external_id"`
	ExternalURL         string               `json:"external_url"`
	HasPublishedRubric  bool                 `json:"has_published_rubric"`
	TopicIsSubtopic     bool                 `json:"topic_is_subtopic"`
	HasKimSubtopics     bool                 `json:"has_kim_subtopics"`
	Status              string               `json:"status"`
	IsPublic            bool                 `json:"is_public"`
	Version             int                  `json:"version"`
	CreatedAt           time.Time            `json:"created_at"`
	UpdatedAt           time.Time            `json:"updated_at"`
	AIFillErrorStep     string               `json:"ai_fill_error_step"`
	AIFillErrorMessage  string               `json:"ai_fill_error_message"`
	AIFillFailedAt      *time.Time           `json:"ai_fill_failed_at"`
	KimChangedAt        *time.Time           `json:"kim_changed_at"`
	PreviousKimNumber   *int                 `json:"previous_kim_number"`
	Options             []taskOptionResponse `json:"options"`
}

type taskPageResponse struct {
	Items    []taskResponse `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

type taskOptionResponse struct {
	ID        uuid.UUID `json:"id"`
	Position  int       `json:"position"`
	ContentMD string    `json:"content_md"`
	IsCorrect bool      `json:"is_correct"`
}

type taskVersionResponse struct {
	ID                  uuid.UUID       `json:"id"`
	TaskID              uuid.UUID       `json:"task_id"`
	Version             int             `json:"version"`
	StatementMD         string          `json:"statement_md"`
	AnswerSpec          json.RawMessage `json:"answer_spec"`
	AnswerDisplay       string          `json:"answer_display"`
	ReferenceSolutionMD string          `json:"reference_solution_md"`
	Difficulty          string          `json:"difficulty"`
	KimNumberID         uuid.UUID       `json:"kim_number_id"`
	TopicID             *uuid.UUID      `json:"topic_id"`
	Source              string          `json:"source"`
	SourceRef           string          `json:"source_ref"`
	CreatedAt           time.Time       `json:"created_at"`
}

type taskChangeFieldResponse struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type taskChangeResponse struct {
	ID         uuid.UUID                 `json:"id"`
	CreatedAt  time.Time                 `json:"created_at"`
	Action     string                    `json:"action"`
	ActorID    uuid.UUID                 `json:"actor_id"`
	ActorRole  string                    `json:"actor_role"`
	ActorEmail string                    `json:"actor_email"`
	Changes    []taskChangeFieldResponse `json:"changes"`
}

type taskAttachmentResponse struct {
	ID         uuid.UUID `json:"id"`
	TaskID     uuid.UUID `json:"task_id"`
	Kind       string    `json:"kind"`
	StorageKey string    `json:"storage_key"`
	URL        string    `json:"url"`
	Alt        string    `json:"alt"`
	CreatedAt  time.Time `json:"created_at"`
}

type variantTaskResponse struct {
	Position int       `json:"position"`
	TaskID   uuid.UUID `json:"task_id"`
	Points   int       `json:"points"`
}

type variantResponse struct {
	ID              uuid.UUID             `json:"id"`
	ExamYearID      uuid.UUID             `json:"exam_year_id"`
	Title           string                `json:"title"`
	Kind            string                `json:"kind"`
	DurationMinutes int                   `json:"duration_minutes"`
	Status          string                `json:"status"`
	CreatedAt       time.Time             `json:"created_at"`
	UpdatedAt       time.Time             `json:"updated_at"`
	Tasks           []variantTaskResponse `json:"tasks,omitempty"`
}

type rubricResponse struct {
	ID          uuid.UUID                 `json:"id"`
	KimNumberID uuid.UUID                 `json:"kim_number_id"`
	ExamYearID  uuid.UUID                 `json:"exam_year_id"`
	Version     int                       `json:"version"`
	Criteria    []content.RubricCriterion `json:"criteria"`
	Status      string                    `json:"status"`
	CreatedAt   time.Time                 `json:"created_at"`
	UpdatedAt   time.Time                 `json:"updated_at"`
}

type scoreScaleResponse struct {
	PrimaryScore int  `json:"primary_score"`
	TestScore    int  `json:"test_score"`
	Grade        *int `json:"grade"`
	MinThreshold *int `json:"min_threshold"`
}

type importReportResponse struct {
	Created  []importCreatedResponse  `json:"created"`
	Skipped  []importSkippedResponse  `json:"skipped"`
	Rejected []importRejectedResponse `json:"rejected"`
}

type importCreatedResponse struct {
	Index  int       `json:"index"`
	TaskID uuid.UUID `json:"task_id"`
}

type importSkippedResponse struct {
	Index  int       `json:"index"`
	TaskID uuid.UUID `json:"task_id,omitempty"`
	Reason string    `json:"reason"`
}

type importRejectedResponse struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

type userResponse struct {
	ID        uuid.UUID   `json:"id"`
	Email     string      `json:"email"`
	Role      auth.Role   `json:"role"`
	Status    auth.Status `json:"status"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

type auditResponse struct {
	ID        uuid.UUID       `json:"id"`
	ActorID   uuid.UUID       `json:"actor_id"`
	ActorRole string          `json:"actor_role"`
	Action    string          `json:"action"`
	Entity    string          `json:"entity"`
	EntityID  *uuid.UUID      `json:"entity_id"`
	Before    json.RawMessage `json:"before,omitempty"`
	After     json.RawMessage `json:"after,omitempty"`
	IP        string          `json:"ip"`
	CreatedAt time.Time       `json:"created_at"`
}

func toExamResponse(exam *content.Exam) examResponse {
	return examResponse{
		ID: exam.ID, Code: exam.Code, Title: exam.Title, Subject: exam.Subject,
		Status: string(exam.Status), SubtopicPromptFile: exam.SubtopicPromptFile,
		TheoryPromptFile: exam.TheoryPromptFile, TargetGrade: exam.TargetGrade,
		CreatedAt: exam.CreatedAt, UpdatedAt: exam.UpdatedAt,
	}
}

func toExamResponses(exams []content.Exam) []examResponse {
	response := make([]examResponse, 0, len(exams))
	for i := range exams {
		response = append(response, toExamResponse(&exams[i]))
	}

	return response
}

func toExamYearResponse(year *content.ExamYear) examYearResponse {
	return examYearResponse{
		ID: year.ID, ExamID: year.ExamID, Year: year.Year, DurationMinutes: year.DurationMinutes,
		Status: string(year.Status), CreatedAt: year.CreatedAt, UpdatedAt: year.UpdatedAt,
	}
}

func toExamYearResponses(years []content.ExamYear) []examYearResponse {
	response := make([]examYearResponse, 0, len(years))
	for i := range years {
		response = append(response, toExamYearResponse(&years[i]))
	}

	return response
}

func toKimNumberResponse(number *content.KimNumber) kimNumberResponse {
	return kimNumberResponse{
		ID: number.ID, ExamYearID: number.ExamYearID, Number: number.Number, Part: number.Part,
		AnswerType: string(number.AnswerType), MaxPrimaryScore: number.MaxPrimaryScore, Title: number.Title,
		Description: number.Description,
		TopicLinks:  []kimTopicLinkResponse{}, FopCodes: []kimFopCodeResponse{},
		CreatedAt: number.CreatedAt, UpdatedAt: number.UpdatedAt,
	}
}

func toKimNumberResponses(numbers []content.KimNumber) []kimNumberResponse {
	response := make([]kimNumberResponse, 0, len(numbers))
	for i := range numbers {
		response = append(response, toKimNumberResponse(&numbers[i]))
	}

	return response
}

func attachKimTopicLinks(responses []kimNumberResponse, codes []content.KimTopicCode) {
	index := make(map[uuid.UUID]int, len(responses))
	for i := range responses {
		index[responses[i].ID] = i
	}
	for _, code := range codes {
		position, ok := index[code.KimNumberID]
		if !ok {
			continue
		}
		responses[position].TopicLinks = append(responses[position].TopicLinks, kimTopicLinkResponse{
			TopicID:     code.TopicID,
			Code:        code.Code,
			TheoryState: string(code.TheoryState),
		})
	}
}

func attachKimFopCodes(responses []kimNumberResponse, codes []content.KimFopCode) {
	index := make(map[uuid.UUID]int, len(responses))
	for i := range responses {
		index[responses[i].ID] = i
	}
	for _, code := range codes {
		position, ok := index[code.KimNumberID]
		if !ok {
			continue
		}
		hierarchy := make([]kimFopHierarchyNodeResponse, 0, len(code.Hierarchy))
		for _, node := range code.Hierarchy {
			topicLinks := make([]kimTopicLinkResponse, 0, len(node.TopicLinks))
			for _, link := range node.TopicLinks {
				topicLinks = append(topicLinks, kimTopicLinkResponse{
					TopicID:     link.TopicID,
					Code:        link.Code,
					TheoryState: string(link.TheoryState),
				})
			}
			hierarchy = append(hierarchy, kimFopHierarchyNodeResponse{
				ID: node.ID, NodeType: string(node.NodeType), Code: node.Code,
				Heading: node.Heading, Title: node.Title, Text: node.Text, Caption: node.Caption,
				Depth: node.Depth, IsTarget: node.IsTarget, IsLeaf: node.IsLeaf,
				TopicLinks: topicLinks,
			})
		}
		responses[position].FopCodes = append(responses[position].FopCodes, kimFopCodeResponse{
			Code: code.Code, Title: code.Title, Hierarchy: hierarchy,
		})
	}
}

func toKimTopicResponses(topics []content.KimTopic) []kimTopicResponse {
	response := make([]kimTopicResponse, 0, len(topics))
	for _, topic := range topics {
		response = append(response, kimTopicResponse{TopicID: topic.TopicID, Weight: topic.Weight})
	}

	return response
}

func toTopicResponse(topic *content.Topic) topicResponse {
	return topicResponse{
		ID: topic.ID, ExamID: topic.ExamID, ParentID: topic.ParentID, Code: topic.Code,
		Title: topic.Title, OrderIndex: topic.OrderIndex, NodeType: string(topic.NodeType),
		Description: topic.Description, TargetGrade: topic.TargetGrade,
		IntroducedInGrade: topic.IntroducedInGrade, RecommendedGrades: topic.RecommendedGrades,
		Content: topic.Content, LearningOutcomes: topic.LearningOutcomes,
		OgeSignificance: topic.OgeSignificance, OgeRelevance: topic.OgeRelevance,
		MethodologicalRecommendations: topic.MethodologicalRecommendations,
		HasTheory:                     topic.HasTheory,
		CreatedAt:                     topic.CreatedAt, UpdatedAt: topic.UpdatedAt,
	}
}

func toTopicResponses(topics []content.Topic) []topicResponse {
	response := make([]topicResponse, 0, len(topics))
	for i := range topics {
		response = append(response, toTopicResponse(&topics[i]))
	}

	return response
}

func toTheoryResponse(theory *content.Theory) theoryResponse {
	markers := content.ParseIllustrations(theory.ContentMD)
	illustrations := make([]theoryIllustrationItem, 0, len(markers))
	for index, marker := range markers {
		illustrations = append(illustrations, theoryIllustrationItem{
			Index: index, Kind: marker.Kind, Caption: marker.Caption, Brief: marker.Brief,
		})
	}

	return theoryResponse{
		ID: theory.ID, TopicID: theory.TopicID, ContentMD: theory.ContentMD, Version: theory.Version,
		Status: string(theory.Status), UpdatedBy: theory.UpdatedBy, CreatedAt: theory.CreatedAt, UpdatedAt: theory.UpdatedAt,
		Illustrations: illustrations,
	}
}

func toTheoryResponses(versions []content.Theory) []theoryResponse {
	response := make([]theoryResponse, 0, len(versions))
	for i := range versions {
		response = append(response, toTheoryResponse(&versions[i]))
	}

	return response
}

func toTheoryBatchRunResponse(run *TheoryBatchRun) theoryBatchRunResponse {
	if run == nil {
		return theoryBatchRunResponse{Items: []theoryBatchItemResponse{}}
	}
	response := theoryBatchRunResponse{
		Status:    string(run.Status),
		Error:     run.Error,
		StartedAt: run.StartedAt,
		UpdatedAt: run.UpdatedAt,
		Counts: theoryBatchCountsResponse{
			Total: run.Counts.Total, Pending: run.Counts.Pending, Running: run.Counts.Running,
			Done: run.Counts.Done, Skipped: run.Counts.Skipped, Errors: run.Counts.Errors,
		},
		Items: make([]theoryBatchItemResponse, 0, len(run.Items)),
	}
	for _, item := range run.Items {
		response.Items = append(response.Items, theoryBatchItemResponse{
			TopicID: item.TopicID, Title: item.Title, Code: item.Code, OrderIndex: item.OrderIndex,
			Status: string(item.Status), Error: item.Error, VersionID: item.VersionID,
		})
	}

	return response
}

func toSubtopicsTheoryStatusResponse(view *SubtopicsTheoryStatusView) subtopicsTheoryStatusResponse {
	response := subtopicsTheoryStatusResponse{
		TopicID:   view.TopicID,
		Subtopics: make([]subtopicTheoryStateResponse, 0, len(view.Subtopics)),
		Summary: subtopicsTheorySummaryResponse{
			Total: view.Summary.Total, WithTheory: view.Summary.WithTheory, WithoutTheory: view.Summary.WithoutTheory,
		},
	}
	for _, subtopic := range view.Subtopics {
		response.Subtopics = append(response.Subtopics, subtopicTheoryStateResponse(subtopic))
	}
	if view.Run != nil {
		run := toTheoryBatchRunResponse(view.Run)
		response.Run = &run
	}

	return response
}

func toTaskResponse(task *content.Task) taskResponse {
	response := taskResponse{
		ID: task.ID, ExamYearID: task.ExamYearID, KimNumberID: task.KimNumberID, TopicID: task.TopicID,
		Difficulty: string(task.Difficulty), StatementMD: task.StatementMD, AnswerSpec: task.AnswerSpec,
		AnswerDisplay: task.AnswerDisplay, ReferenceSolutionMD: task.ReferenceSolutionMD,
		Source: task.Source, SourceRef: task.SourceRef, ExternalID: task.ExternalID, ExternalURL: task.ExternalURL,
		HasPublishedRubric: task.HasPublishedRubric,
		TopicIsSubtopic:    task.TopicIsSubtopic,
		HasKimSubtopics:    task.HasKimSubtopics,
		Status:             string(task.Status), IsPublic: task.IsPublic, Version: task.Version,
		CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
		AIFillErrorStep: task.AIFillErrorStep, AIFillErrorMessage: task.AIFillErrorMessage,
		AIFillFailedAt: task.AIFillFailedAt, KimChangedAt: task.KimChangedAt,
		PreviousKimNumber: task.PreviousKimNumber,
		Options:           make([]taskOptionResponse, 0, len(task.Options)),
	}
	for _, option := range task.Options {
		response.Options = append(response.Options, taskOptionResponse{
			ID: option.ID, Position: option.Position, ContentMD: option.ContentMD, IsCorrect: option.IsCorrect,
		})
	}

	return response
}

func toTaskAIFillStatsResponse(stats content.TaskAIFillStats) taskAIFillStatsResponse {
	return taskAIFillStatsResponse{
		TopicMissing: stats.TopicMissing, SolutionMissing: stats.SolutionMissing,
		AnswerMissing: stats.AnswerMissing, IllustrationsMissing: stats.IllustrationsMissing,
		All: stats.All,
	}
}

func toTaskAIFillStatusResponse(view *TaskAIFillStatusView) taskAIFillStatusResponse {
	response := taskAIFillStatusResponse{
		Log:     make([]taskAIFillLogResponse, 0),
		LastSeq: view.LastSeq,
	}
	if view.Run != nil {
		run := &taskAIFillRunResponse{
			Status: string(view.Run.Status), Error: view.Run.Error, Limit: view.Run.Limit,
			StartedAt: view.Run.StartedAt, UpdatedAt: view.Run.UpdatedAt,
			FinishedAt: view.Run.FinishedAt,
			Counts: taskAIFillCountsResponse{
				Total: view.Run.Counts.Total, Processed: view.Run.Counts.Processed,
				Succeeded: view.Run.Counts.Succeeded, Failed: view.Run.Counts.Failed,
				Skipped: view.Run.Counts.Skipped,
			},
		}
		if view.Run.Current != nil {
			run.Current = &taskAIFillCurrentResponse{
				TaskID: view.Run.Current.TaskID, Statement: view.Run.Current.Statement,
			}
		}
		response.Run = run
	}
	for _, entry := range view.Log {
		var taskID *uuid.UUID
		if entry.TaskID != nil {
			id := *entry.TaskID
			taskID = &id
		}
		response.Log = append(response.Log, taskAIFillLogResponse{
			Seq: entry.Seq, At: entry.At, Kind: entry.Kind, TaskID: taskID,
			TaskLabel: entry.TaskLabel, Message: entry.Message,
		})
	}

	return response
}

func toTaskResponses(tasks []content.Task) []taskResponse {
	response := make([]taskResponse, 0, len(tasks))
	for i := range tasks {
		response = append(response, toTaskResponse(&tasks[i]))
	}

	return response
}

func toTaskVersionResponses(versions []content.TaskVersion) []taskVersionResponse {
	response := make([]taskVersionResponse, 0, len(versions))
	for _, version := range versions {
		response = append(response, taskVersionResponse{
			ID: version.ID, TaskID: version.TaskID, Version: version.Version, StatementMD: version.StatementMD,
			AnswerSpec: version.AnswerSpec, AnswerDisplay: version.AnswerDisplay,
			ReferenceSolutionMD: version.ReferenceSolutionMD, Difficulty: string(version.Difficulty),
			KimNumberID: version.KimNumberID, TopicID: version.TopicID, Source: version.Source,
			SourceRef: version.SourceRef, CreatedAt: version.CreatedAt,
		})
	}

	return response
}

func toTaskChangeResponses(changes []TaskChange) []taskChangeResponse {
	response := make([]taskChangeResponse, 0, len(changes))
	for _, change := range changes {
		item := taskChangeResponse{
			ID: change.ID, CreatedAt: change.CreatedAt, Action: change.Action,
			ActorID: change.ActorID, ActorRole: change.ActorRole, ActorEmail: change.ActorEmail,
			Changes: make([]taskChangeFieldResponse, 0, len(change.Changes)),
		}
		for _, field := range change.Changes {
			item.Changes = append(item.Changes, taskChangeFieldResponse{
				Field: field.Field, Label: field.Label, Before: field.Before, After: field.After,
			})
		}
		response = append(response, item)
	}

	return response
}

func toTaskAttachmentResponse(attachment *content.TaskAttachment) taskAttachmentResponse {
	return taskAttachmentResponse{
		ID: attachment.ID, TaskID: attachment.TaskID, Kind: attachment.Kind, StorageKey: attachment.StorageKey,
		URL: attachment.URL, Alt: attachment.Alt, CreatedAt: attachment.CreatedAt,
	}
}

func toTaskAttachmentResponses(attachments []content.TaskAttachment) []taskAttachmentResponse {
	response := make([]taskAttachmentResponse, 0, len(attachments))
	for i := range attachments {
		response = append(response, toTaskAttachmentResponse(&attachments[i]))
	}

	return response
}

func toVariantResponse(variant *content.Variant) variantResponse {
	response := variantResponse{
		ID: variant.ID, ExamYearID: variant.ExamYearID, Title: variant.Title, Kind: string(variant.Kind),
		DurationMinutes: variant.DurationMinutes, Status: string(variant.Status),
		CreatedAt: variant.CreatedAt, UpdatedAt: variant.UpdatedAt,
	}
	for _, task := range variant.Tasks {
		response.Tasks = append(response.Tasks, variantTaskResponse{
			Position: task.Position, TaskID: task.TaskID, Points: task.Points,
		})
	}

	return response
}

func toVariantResponses(variants []content.Variant) []variantResponse {
	response := make([]variantResponse, 0, len(variants))
	for i := range variants {
		response = append(response, toVariantResponse(&variants[i]))
	}

	return response
}

func toRubricResponse(rubric *content.Rubric) rubricResponse {
	return rubricResponse{
		ID: rubric.ID, KimNumberID: rubric.KimNumberID, ExamYearID: rubric.ExamYearID,
		Version: rubric.Version, Criteria: rubric.Criteria, Status: string(rubric.Status),
		CreatedAt: rubric.CreatedAt, UpdatedAt: rubric.UpdatedAt,
	}
}

func toRubricResponses(rubrics []content.Rubric) []rubricResponse {
	response := make([]rubricResponse, 0, len(rubrics))
	for i := range rubrics {
		response = append(response, toRubricResponse(&rubrics[i]))
	}

	return response
}

func toScoreScaleResponses(scales []content.ScoreScale) []scoreScaleResponse {
	response := make([]scoreScaleResponse, 0, len(scales))
	for _, scale := range scales {
		response = append(response, scoreScaleResponse{
			PrimaryScore: scale.PrimaryScore, TestScore: scale.TestScore,
			Grade: scale.Grade, MinThreshold: scale.MinThreshold,
		})
	}

	return response
}

func toImportReportResponse(report *content.ImportReport) importReportResponse {
	response := importReportResponse{
		Created:  make([]importCreatedResponse, 0, len(report.Created)),
		Skipped:  make([]importSkippedResponse, 0, len(report.Skipped)),
		Rejected: make([]importRejectedResponse, 0, len(report.Rejected)),
	}
	for _, item := range report.Created {
		response.Created = append(response.Created, importCreatedResponse{Index: item.Index, TaskID: item.TaskID})
	}
	for _, item := range report.Skipped {
		response.Skipped = append(response.Skipped, importSkippedResponse{Index: item.Index, TaskID: item.TaskID, Reason: item.Reason})
	}
	for _, item := range report.Rejected {
		response.Rejected = append(response.Rejected, importRejectedResponse{Index: item.Index, Reason: item.Reason})
	}

	return response
}

func toUserResponse(summary UserSummary) userResponse {
	return userResponse(summary)
}

func toUserResponses(summaries []UserSummary) []userResponse {
	response := make([]userResponse, 0, len(summaries))
	for _, summary := range summaries {
		response = append(response, toUserResponse(summary))
	}

	return response
}

func toAuditResponses(entries []AuditEntry) []auditResponse {
	response := make([]auditResponse, 0, len(entries))
	for _, entry := range entries {
		response = append(response, auditResponse(entry))
	}

	return response
}

type promptRequest struct {
	Code           string          `json:"code" form:"code"`
	Subject        string          `json:"subject" form:"subject"`
	AnswerKind     string          `json:"answer_kind" form:"answer_kind"`
	SystemPrompt   string          `json:"system_prompt" form:"system_prompt"`
	UserPrompt     string          `json:"user_prompt" form:"user_prompt"`
	ResponseSchema json.RawMessage `json:"response_schema" form:"response_schema"`
}

type promptCriterionRequest struct {
	Code        string  `json:"code"`
	Description string  `json:"description"`
	MaxPoints   float64 `json:"max_points"`
}

type promptTestRequest struct {
	StatementMD         string                   `json:"statement_md" form:"statement_md"`
	ReferenceSolutionMD string                   `json:"reference_solution_md" form:"reference_solution_md"`
	Answer              string                   `json:"answer" form:"answer"`
	MaxPoints           float64                  `json:"max_points" form:"max_points"`
	Criteria            []promptCriterionRequest `json:"criteria"`
}

type reviewCriterionRequest struct {
	Code   string  `json:"code"`
	Points float64 `json:"points"`
}

type reviewDecideRequest struct {
	AwardedPoints float64                  `json:"awarded_points" form:"awarded_points"`
	Comment       string                   `json:"comment" form:"comment"`
	Criteria      []reviewCriterionRequest `json:"criteria"`
}

type promptResponse struct {
	ID             uuid.UUID       `json:"id"`
	Code           string          `json:"code"`
	Subject        string          `json:"subject"`
	AnswerKind     string          `json:"answer_kind"`
	Version        int             `json:"version"`
	SystemPrompt   string          `json:"system_prompt"`
	UserPrompt     string          `json:"user_prompt"`
	ResponseSchema json.RawMessage `json:"response_schema"`
	Status         string          `json:"status"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type promptTestResponse struct {
	Verdict         string          `json:"verdict"`
	AwardedPoints   float64         `json:"awarded_points"`
	MaxPoints       float64         `json:"max_points"`
	Confidence      float64         `json:"confidence"`
	NeedsHuman      bool            `json:"needs_human"`
	Criteria        json.RawMessage `json:"criteria"`
	Comment         string          `json:"comment"`
	Recommendations string          `json:"recommendations"`
	TemplateVersion int             `json:"template_version"`
	Model           string          `json:"model"`
}

type reviewResponse struct {
	ID         uuid.UUID       `json:"id"`
	Kind       string          `json:"kind"`
	RefID      uuid.UUID       `json:"ref_id"`
	Priority   int             `json:"priority"`
	Status     string          `json:"status"`
	AssigneeID *uuid.UUID      `json:"assignee_id"`
	Snapshot   json.RawMessage `json:"snapshot"`
	AIDraft    json.RawMessage `json:"ai_draft"`
	MaxPoints  float64         `json:"max_points"`
	SLAAt      *time.Time      `json:"sla_at"`
	Overdue    bool            `json:"overdue"`
	AssignedAt *time.Time      `json:"assigned_at"`
	DecidedAt  *time.Time      `json:"decided_at"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

func toPromptResponse(template *ai.Template) promptResponse {
	return promptResponse{
		ID: template.ID, Code: template.Code, Subject: template.Subject, AnswerKind: template.AnswerKind,
		Version: template.Version, SystemPrompt: template.SystemPrompt, UserPrompt: template.UserPrompt,
		ResponseSchema: template.ResponseSchema, Status: string(template.Status),
		CreatedAt: template.CreatedAt, UpdatedAt: template.UpdatedAt,
	}
}

func toPromptResponses(templates []ai.Template) []promptResponse {
	response := make([]promptResponse, 0, len(templates))
	for i := range templates {
		response = append(response, toPromptResponse(&templates[i]))
	}

	return response
}

func toPromptTestResponse(result *ai.ExtendedCheckResult) promptTestResponse {
	criteria, _ := json.Marshal(result.Criteria)

	return promptTestResponse{
		Verdict: result.Verdict, AwardedPoints: result.AwardedPoints, MaxPoints: result.MaxPoints,
		Confidence: result.Confidence, NeedsHuman: result.NeedsHuman, Criteria: criteria,
		Comment: result.Comment, Recommendations: result.Recommendations,
		TemplateVersion: result.TemplateVersion, Model: result.Model,
	}
}

func toReviewResponse(item *review.QueueItem) reviewResponse {
	overdue := item.SLAAt != nil && item.Status != review.StatusDecided && item.SLAAt.Before(time.Now())

	return reviewResponse{
		ID: item.ID, Kind: string(item.Kind), RefID: item.RefID, Priority: item.Priority,
		Status: string(item.Status), AssigneeID: item.AssigneeID, Snapshot: item.Snapshot,
		AIDraft: item.AIDraft, MaxPoints: item.MaxPoints, SLAAt: item.SLAAt, Overdue: overdue,
		AssignedAt: item.AssignedAt, DecidedAt: item.DecidedAt, CreatedAt: item.CreatedAt,
		UpdatedAt: item.UpdatedAt,
	}
}

func toReviewResponses(items []review.QueueItem) []reviewResponse {
	response := make([]reviewResponse, 0, len(items))
	for i := range items {
		response = append(response, toReviewResponse(&items[i]))
	}

	return response
}

type importJobRequest struct {
	Kind       string                   `json:"kind" form:"kind"`
	ExamYearID string                   `json:"exam_year_id" form:"exam_year_id"`
	Settings   importJobSettingsRequest `json:"settings"`
}

type importJobSettingsRequest struct {
	PageSize          int      `json:"page_size"`
	DelayMS           int      `json:"delay_ms"`
	MaxAttempts       int      `json:"max_attempts"`
	MaxItemsPerDay    int      `json:"max_items_per_day"`
	Concurrency       int      `json:"concurrency"`
	UseExternalAnswer bool     `json:"use_external_answer"`
	SourceBank        string   `json:"source_bank"`
	ProjectGUID       string   `json:"project_guid"`
	ListURL           string   `json:"list_url"`
	SdamgiaURL        string   `json:"sdamgia_url"`
	KesCodes          []string `json:"kes_codes"`
	PageFrom          int      `json:"page_from"`
	PageTo            int      `json:"page_to"`
}

type cloneExamYearRequest struct {
	SourceExamYearID string `json:"source_exam_year_id" form:"source_exam_year_id"`
	TargetExamYearID string `json:"target_exam_year_id" form:"target_exam_year_id"`
}

type cloneExamYearResponse struct {
	SourceYearID      uuid.UUID `json:"source_exam_year_id"`
	TargetYearID      uuid.UUID `json:"target_exam_year_id"`
	TasksCopied       int       `json:"tasks_copied"`
	TasksSkipped      int       `json:"tasks_skipped"`
	RubricsCopied     int       `json:"rubrics_copied"`
	ScoreScalesCopied int       `json:"score_scales_copied"`
	AttachmentsCopied int       `json:"attachments_copied"`
	MissingNumbers    []int     `json:"missing_numbers"`
	Warnings          []string  `json:"warnings"`
}

func toCloneExamYearResponse(report *content.ExamYearCloneReport) cloneExamYearResponse {
	return cloneExamYearResponse{
		SourceYearID:      report.SourceYearID,
		TargetYearID:      report.TargetYearID,
		TasksCopied:       report.TasksCopied,
		TasksSkipped:      report.TasksSkipped,
		RubricsCopied:     report.RubricsCopied,
		ScoreScalesCopied: report.ScoreScalesCopied,
		AttachmentsCopied: report.AttachmentsCopied,
		MissingNumbers:    report.MissingNumbers,
		Warnings:          report.Warnings,
	}
}

type importPresetResponse struct {
	ExamYearID  uuid.UUID `json:"exam_year_id"`
	SourceBank  string    `json:"source_bank"`
	ProjectGUID string    `json:"project_guid"`
	ListURL     string    `json:"list_url"`
	SdamgiaURL  string    `json:"sdamgia_url"`
}

type importMatchDecisionRequest struct {
	Status string `json:"status" form:"status"`
}

type importItemConfirmRequest struct {
	Answer string `json:"answer" form:"answer"`
}

type importItemMappingRequest struct {
	AnswerType  string `json:"answer_type" form:"answer_type"`
	KimNumberID string `json:"kim_number_id" form:"kim_number_id"`
	TopicID     string `json:"topic_id" form:"topic_id"`
}

type importJobResponse struct {
	ID             uuid.UUID                 `json:"id"`
	Kind           string                    `json:"kind"`
	ExamYearID     uuid.UUID                 `json:"exam_year_id"`
	Status         string                    `json:"status"`
	Settings       content.ImportJobSettings `json:"settings"`
	Cursor         content.ImportCursor      `json:"cursor"`
	Total          int                       `json:"total"`
	Processed      int                       `json:"processed"`
	Verified       int                       `json:"verified"`
	NeedsReview    int                       `json:"needs_review"`
	Failed         int                       `json:"failed"`
	DailyProcessed int                       `json:"daily_processed"`
	LimitReached   bool                      `json:"limit_reached"`
	LastError      string                    `json:"last_error"`
	CreatedBy      *uuid.UUID                `json:"created_by"`
	StartedAt      *time.Time                `json:"started_at"`
	FinishedAt     *time.Time                `json:"finished_at"`
	CreatedAt      time.Time                 `json:"created_at"`
	UpdatedAt      time.Time                 `json:"updated_at"`
}

type importJobDetailResponse struct {
	importJobResponse
	Counts  map[string]int         `json:"counts"`
	Reasons []importReasonResponse `json:"reasons"`
}

type importReasonResponse struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type importItemResponse struct {
	ID              uuid.UUID              `json:"id"`
	JobID           uuid.UUID              `json:"job_id"`
	ExamYearID      uuid.UUID              `json:"exam_year_id"`
	Source          string                 `json:"source"`
	ExternalID      string                 `json:"external_id"`
	ExternalGUID    string                 `json:"external_guid"`
	SourceURL       string                 `json:"source_url"`
	Status          string                 `json:"status"`
	AnswerType      string                 `json:"answer_type"`
	KesCodes        []string               `json:"kes_codes"`
	KimNumberID     *uuid.UUID             `json:"kim_number_id"`
	TopicID         *uuid.UUID             `json:"topic_id"`
	Difficulty      string                 `json:"difficulty"`
	MaxPrimaryScore float64                `json:"max_primary_score"`
	StatementMD     string                 `json:"statement_md"`
	StatementRaw    string                 `json:"statement_raw"`
	Images          []content.ImportImage  `json:"images"`
	Options         []content.ImportOption `json:"options"`
	AnswerCandidate string                 `json:"answer_candidate"`
	AnswerDisplay   string                 `json:"answer_display"`
	AnswerVerified  bool                   `json:"answer_verified"`
	AIAttempts      int                    `json:"ai_attempts"`
	SolveAttempts   int                    `json:"solve_attempts"`
	TaskID          *uuid.UUID             `json:"task_id"`
	Incomplete      bool                   `json:"incomplete"`
	Error           string                 `json:"error"`
	ReviewReason    string                 `json:"review_reason"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
}

type externalTaskResponse struct {
	ID          uuid.UUID `json:"id"`
	Source      string    `json:"source"`
	ExternalID  string    `json:"external_id"`
	URL         string    `json:"url"`
	StatementMD string    `json:"statement_md"`
	AnswerText  string    `json:"answer_text"`
	SolutionMD  string    `json:"solution_md"`
	FetchedAt   time.Time `json:"fetched_at"`
}

type externalMatchResponse struct {
	ID             uuid.UUID             `json:"id"`
	ExternalTaskID uuid.UUID             `json:"external_task_id"`
	ImportItemID   uuid.UUID             `json:"import_item_id"`
	Score          float64               `json:"score"`
	Method         string                `json:"method"`
	Status         string                `json:"status"`
	DecidedBy      *uuid.UUID            `json:"decided_by"`
	External       *externalTaskResponse `json:"external,omitempty"`
	CreatedAt      time.Time             `json:"created_at"`
	UpdatedAt      time.Time             `json:"updated_at"`
}

type importItemCardResponse struct {
	Item    importItemResponse      `json:"item"`
	Matches []externalMatchResponse `json:"matches"`
}

func toImportJobResponse(job *content.ImportJob) importJobResponse {
	return importJobResponse{
		ID: job.ID, Kind: string(job.Kind), ExamYearID: job.ExamYearID, Status: string(job.Status),
		Settings: job.Settings, Cursor: job.Cursor, Total: job.Total, Processed: job.Processed,
		Verified: job.Verified, NeedsReview: job.NeedsReview, Failed: job.Failed,
		DailyProcessed: job.DailyProcessed, LimitReached: job.LimitReached, LastError: job.LastError,
		CreatedBy: job.CreatedBy, StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
		CreatedAt: job.CreatedAt, UpdatedAt: job.UpdatedAt,
	}
}

func toImportJobResponses(jobs []content.ImportJob) []importJobResponse {
	result := make([]importJobResponse, 0, len(jobs))
	for index := range jobs {
		result = append(result, toImportJobResponse(&jobs[index]))
	}

	return result
}

func toImportItemResponse(item *content.ImportQueueItem) importItemResponse {
	return importItemResponse{
		ID: item.ID, JobID: item.JobID, ExamYearID: item.ExamYearID, Source: item.Source, ExternalID: item.ExternalID,
		ExternalGUID: item.ExternalGUID, SourceURL: item.SourceURL, Status: string(item.Status),
		AnswerType: item.AnswerType, KesCodes: item.KesCodes, KimNumberID: item.KimNumberID,
		TopicID: item.TopicID, Difficulty: string(item.Difficulty), MaxPrimaryScore: item.MaxPrimaryScore,
		StatementMD: item.StatementMD, StatementRaw: item.StatementRaw, Images: item.Images,
		Options: item.Options, AnswerCandidate: item.AnswerCandidate, AnswerDisplay: item.AnswerDisplay,
		AnswerVerified: item.AnswerVerified, AIAttempts: item.AIAttempts, SolveAttempts: item.SolveAttempts,
		TaskID: item.TaskID, Incomplete: item.Incomplete, Error: item.Error, ReviewReason: item.ReviewReason,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func toImportItemResponses(items []content.ImportQueueItem) []importItemResponse {
	result := make([]importItemResponse, 0, len(items))
	for index := range items {
		result = append(result, toImportItemResponse(&items[index]))
	}

	return result
}

func toExternalTaskResponse(task *content.ExternalTask) externalTaskResponse {
	return externalTaskResponse{
		ID: task.ID, Source: task.Source, ExternalID: task.ExternalID, URL: task.URL,
		StatementMD: task.StatementMD, AnswerText: task.AnswerText, SolutionMD: task.SolutionMD,
		FetchedAt: task.FetchedAt,
	}
}

func toExternalMatchResponse(match content.ExternalTaskMatch, external *content.ExternalTask) externalMatchResponse {
	response := externalMatchResponse{
		ID: match.ID, ExternalTaskID: match.ExternalTaskID, ImportItemID: match.ImportItemID,
		Score: match.Score, Method: string(match.Method), Status: string(match.Status),
		DecidedBy: match.DecidedBy, CreatedAt: match.CreatedAt, UpdatedAt: match.UpdatedAt,
	}
	if external != nil {
		converted := toExternalTaskResponse(external)
		response.External = &converted
	}

	return response
}

type aiRequestResponse struct {
	ID              uuid.UUID       `json:"id"`
	Kind            string          `json:"kind"`
	UserID          *uuid.UUID      `json:"user_id"`
	TemplateID      *uuid.UUID      `json:"template_id"`
	TemplateVersion int             `json:"template_version"`
	Model           string          `json:"model"`
	Payload         json.RawMessage `json:"payload"`
	Response        string          `json:"response"`
	Status          string          `json:"status"`
	ErrorText       string          `json:"error_text"`
	TokensIn        int             `json:"tokens_in"`
	TokensOut       int             `json:"tokens_out"`
	Cost            float64         `json:"cost"`
	LatencyMS       int             `json:"latency_ms"`
	CreatedAt       time.Time       `json:"created_at"`
}

type aiRequestPageResponse struct {
	Items    []aiRequestResponse `json:"items"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}

type aiUsageResponse struct {
	Day       string  `json:"day"`
	Requests  int     `json:"requests"`
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	Cost      float64 `json:"cost"`
	Errors    int     `json:"errors"`
}

func toAIRequestResponse(request ai.Request) aiRequestResponse {
	return aiRequestResponse{
		ID: request.ID, Kind: request.Kind, UserID: request.UserID, TemplateID: request.TemplateID,
		TemplateVersion: request.TemplateVersion, Model: request.Model, Payload: request.Payload,
		Response: request.Response, Status: string(request.Status), ErrorText: request.ErrorText,
		TokensIn: request.TokensIn, TokensOut: request.TokensOut, Cost: request.Cost,
		LatencyMS: request.LatencyMS, CreatedAt: request.CreatedAt,
	}
}

func toAIRequestResponses(requests []ai.Request) []aiRequestResponse {
	result := make([]aiRequestResponse, 0, len(requests))
	for _, request := range requests {
		result = append(result, toAIRequestResponse(request))
	}

	return result
}

func toAIUsageResponses(usage []ai.UsageDaily) []aiUsageResponse {
	result := make([]aiUsageResponse, 0, len(usage))
	for _, day := range usage {
		result = append(result, aiUsageResponse{
			Day: day.Day.Format("2006-01-02"), Requests: day.Requests, TokensIn: day.TokensIn,
			TokensOut: day.TokensOut, Cost: day.Cost, Errors: day.Errors,
		})
	}

	return result
}

type aiProviderRequest struct {
	Name    string `json:"name" form:"name"`
	BaseURL string `json:"base_url" form:"base_url"`
	APIKey  string `json:"api_key" form:"api_key"`
}

type aiStatusRequest struct {
	Status string `json:"status" form:"status"`
}

type aiModelRequest struct {
	ProviderID      string  `json:"provider_id" form:"provider_id"`
	DisplayName     string  `json:"display_name" form:"display_name"`
	ModelName       string  `json:"model_name" form:"model_name"`
	Temperature     float64 `json:"temperature" form:"temperature"`
	MaxTokens       int     `json:"max_tokens" form:"max_tokens"`
	CostPer1KTokens float64 `json:"cost_per_1k_tokens" form:"cost_per_1k_tokens"`
	SupportsImages  bool    `json:"supports_images" form:"supports_images"`
}

type aiModelRouteItem struct {
	Role    string  `json:"role"`
	ModelID *string `json:"model_id"`
}

type aiModelRoutesRequest struct {
	Roles []aiModelRouteItem `json:"roles"`
}

type aiOperationRouteRequest struct {
	Role string `json:"role" form:"role"`
}

type aiProviderResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	BaseURL   string    `json:"base_url"`
	HasAPIKey bool      `json:"has_api_key"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type aiModelResponse struct {
	ID              uuid.UUID `json:"id"`
	ProviderID      uuid.UUID `json:"provider_id"`
	DisplayName     string    `json:"display_name"`
	ModelName       string    `json:"model_name"`
	Temperature     float64   `json:"temperature"`
	MaxTokens       int       `json:"max_tokens"`
	CostPer1KTokens float64   `json:"cost_per_1k_tokens"`
	SupportsImages  bool      `json:"supports_images"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type aiModelRouteResponse struct {
	Role    string     `json:"role"`
	ModelID *uuid.UUID `json:"model_id"`
}

type aiOperationRouteResponse struct {
	Operation string `json:"operation"`
	Role      string `json:"role"`
}

func toAIProviderResponse(provider *ai.Provider) aiProviderResponse {
	return aiProviderResponse{
		ID: provider.ID, Name: provider.Name, BaseURL: provider.BaseURL,
		HasAPIKey: provider.HasAPIKey, Status: string(provider.Status),
		CreatedAt: provider.CreatedAt, UpdatedAt: provider.UpdatedAt,
	}
}

func toAIProviderResponses(providers []ai.Provider) []aiProviderResponse {
	result := make([]aiProviderResponse, 0, len(providers))
	for _, provider := range providers {
		result = append(result, toAIProviderResponse(&provider))
	}

	return result
}

func toAIModelResponse(model *ai.Model) aiModelResponse {
	return aiModelResponse{
		ID: model.ID, ProviderID: model.ProviderID, DisplayName: model.DisplayName,
		ModelName: model.ModelName, Temperature: model.Temperature, MaxTokens: model.MaxTokens,
		CostPer1KTokens: model.CostPer1KTokens, SupportsImages: model.SupportsImages,
		Status: string(model.Status), CreatedAt: model.CreatedAt, UpdatedAt: model.UpdatedAt,
	}
}

func toAIModelResponses(models []ai.Model) []aiModelResponse {
	result := make([]aiModelResponse, 0, len(models))
	for _, model := range models {
		result = append(result, toAIModelResponse(&model))
	}

	return result
}

func toAIModelRouteResponses(routes []ai.ModelRoute) []aiModelRouteResponse {
	result := make([]aiModelRouteResponse, 0, len(routes))
	for _, route := range routes {
		result = append(result, aiModelRouteResponse{Role: string(route.Role), ModelID: route.ModelID})
	}

	return result
}

func toAIOperationRouteResponses(routes []ai.OperationRoute) []aiOperationRouteResponse {
	result := make([]aiOperationRouteResponse, 0, len(routes))
	for _, route := range routes {
		result = append(result, aiOperationRouteResponse{Operation: route.Operation, Role: string(route.Role)})
	}

	return result
}

type kesPreviewRequest struct {
	ExamYearID string `json:"exam_year_id"`
}

type kesApplyRequest struct {
	ExamYearID string `json:"exam_year_id"`
	SourceHash string `json:"source_hash"`
}

type kesBindTopicRequest struct {
	TopicID *string `json:"topic_id"`
}

type kesCodifierResponse struct {
	ID         uuid.UUID `json:"id"`
	ExamYearID uuid.UUID `json:"exam_year_id"`
	Source     string    `json:"source"`
	SourceURL  string    `json:"source_url"`
	SourceHash string    `json:"source_hash"`
	FetchedAt  time.Time `json:"fetched_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type kesElementResponse struct {
	ID              uuid.UUID  `json:"id"`
	ParentID        *uuid.UUID `json:"parent_id"`
	Code            string     `json:"code"`
	Title           string     `json:"title"`
	OrderIndex      int        `json:"order_index"`
	Level           string     `json:"level"`
	StudyClass      string     `json:"study_class"`
	InPreviousYears *bool      `json:"in_previous_years"`
	Included        bool       `json:"included"`
	RemovedAt       *time.Time `json:"removed_at"`
	TopicID         *uuid.UUID `json:"topic_id"`
	TopicTitle      string     `json:"topic_title"`
}

type kesSnapshotResponse struct {
	Codifier                *kesCodifierResponse `json:"codifier"`
	Elements                []kesElementResponse `json:"elements"`
	TopicNames              map[string]string    `json:"topic_names"`
	ImportAvailable         bool                 `json:"import_available"`
	ImportUnavailableReason string               `json:"import_unavailable_reason"`
}

type kesDiffItemResponse struct {
	Code          string `json:"code"`
	Title         string `json:"title"`
	PreviousTitle string `json:"previous_title,omitempty"`
}

type kesSuggestionResponse struct {
	ElementCode  string    `json:"element_code"`
	ElementTitle string    `json:"element_title"`
	TopicID      uuid.UUID `json:"topic_id"`
	TopicCode    string    `json:"topic_code"`
	TopicTitle   string    `json:"topic_title"`
}

type kesPreviewResponse struct {
	Source       string                  `json:"source"`
	SourceURL    string                  `json:"source_url"`
	SourceHash   string                  `json:"source_hash"`
	FetchedAt    time.Time               `json:"fetched_at"`
	ElementCount int                     `json:"element_count"`
	Added        []kesDiffItemResponse   `json:"added"`
	Removed      []kesDiffItemResponse   `json:"removed"`
	Renamed      []kesDiffItemResponse   `json:"renamed"`
	Suggestions  []kesSuggestionResponse `json:"suggestions"`
}

type kesApplyResponse struct {
	SourceHash string `json:"source_hash"`
	Added      int    `json:"added"`
	Updated    int    `json:"updated"`
	Removed    int    `json:"removed"`
}

type kesTopicGenerationRequest struct {
	ExamYearID string `json:"exam_year_id"`
}

type kesTopicCreationResponse struct {
	Code       string `json:"code"`
	Title      string `json:"title"`
	ParentCode string `json:"parent_code"`
	OrderIndex int    `json:"order_index"`
}

type kesTopicGenerationPreviewResponse struct {
	Create       []kesTopicCreationResponse `json:"create"`
	Skipped      []string                   `json:"skipped"`
	BindingCount int                        `json:"binding_count"`
}

type kesTopicGenerationApplyResponse struct {
	Created int `json:"created"`
	Bound   int `json:"bound"`
	Skipped int `json:"skipped"`
}

func toKesSnapshotResponse(view *content.KesSnapshotView) kesSnapshotResponse {
	response := kesSnapshotResponse{Elements: []kesElementResponse{}, TopicNames: map[string]string{}}
	if view == nil {
		return response
	}
	response.ImportAvailable = view.ImportAvailable
	response.ImportUnavailableReason = view.ImportUnavailableReason
	if view.Codifier == nil {
		return response
	}
	response.Codifier = &kesCodifierResponse{
		ID: view.Codifier.ID, ExamYearID: view.Codifier.ExamYearID,
		Source: view.Codifier.Source, SourceURL: view.Codifier.SourceURL,
		SourceHash: hex.EncodeToString(view.Codifier.SourceHash),
		FetchedAt:  view.Codifier.FetchedAt, UpdatedAt: view.Codifier.UpdatedAt,
	}
	response.Elements = toKesElementResponses(view.Elements, view.TopicNames)
	for id, title := range view.TopicNames {
		response.TopicNames[id.String()] = title
	}

	return response
}

func toKesElementResponse(element content.KesElement, topicNames map[uuid.UUID]string) kesElementResponse {
	response := kesElementResponse{
		ID: element.ID, ParentID: element.ParentID, Code: element.Code, Title: element.Title,
		OrderIndex: element.OrderIndex, Level: element.Level, StudyClass: element.StudyClass,
		InPreviousYears: element.InPreviousYears, Included: element.Included,
		RemovedAt: element.RemovedAt, TopicID: element.TopicID,
	}
	if element.TopicID != nil {
		response.TopicTitle = topicNames[*element.TopicID]
	}

	return response
}

func toKesElementResponses(elements []content.KesElement, topicNames map[uuid.UUID]string) []kesElementResponse {
	result := make([]kesElementResponse, 0, len(elements))
	for _, element := range elements {
		result = append(result, toKesElementResponse(element, topicNames))
	}

	return result
}

func toKesPreviewResponse(preview *content.KesImportPreview) kesPreviewResponse {
	response := kesPreviewResponse{
		Source: preview.Source, SourceURL: preview.SourceURL,
		SourceHash: hex.EncodeToString(preview.SourceHash), FetchedAt: preview.FetchedAt,
		ElementCount: preview.ElementCount,
		Added:        toKesDiffItemResponses(preview.Diff.Added),
		Removed:      toKesDiffItemResponses(preview.Diff.Removed),
		Renamed:      toKesDiffItemResponses(preview.Diff.Renamed),
		Suggestions:  make([]kesSuggestionResponse, 0, len(preview.Suggestions)),
	}
	for _, suggestion := range preview.Suggestions {
		response.Suggestions = append(response.Suggestions, kesSuggestionResponse{
			ElementCode: suggestion.ElementCode, ElementTitle: suggestion.ElementTitle,
			TopicID: suggestion.TopicID, TopicCode: suggestion.TopicCode, TopicTitle: suggestion.TopicTitle,
		})
	}

	return response
}

func toKesDiffItemResponses(items []content.KesDiffItem) []kesDiffItemResponse {
	result := make([]kesDiffItemResponse, 0, len(items))
	for _, item := range items {
		result = append(result, kesDiffItemResponse{Code: item.Code, Title: item.Title, PreviousTitle: item.PreviousTitle})
	}

	return result
}

func toKesApplyResponse(result *content.KesImportResult) kesApplyResponse {
	return kesApplyResponse{
		SourceHash: hex.EncodeToString(result.SourceHash),
		Added:      result.Added, Updated: result.Updated, Removed: result.Removed,
	}
}

func toKesTopicGenerationPreviewResponse(preview *content.KesTopicGenerationPreview) kesTopicGenerationPreviewResponse {
	response := kesTopicGenerationPreviewResponse{
		Create:       make([]kesTopicCreationResponse, 0, len(preview.Create)),
		Skipped:      preview.Skipped,
		BindingCount: preview.BindingCount,
	}
	if response.Skipped == nil {
		response.Skipped = []string{}
	}
	for _, creation := range preview.Create {
		response.Create = append(response.Create, kesTopicCreationResponse{
			Code: creation.Code, Title: creation.Title,
			ParentCode: creation.ParentCode, OrderIndex: creation.OrderIndex,
		})
	}

	return response
}

func toKesTopicGenerationApplyResponse(result *content.KesTopicGenerationResult) kesTopicGenerationApplyResponse {
	return kesTopicGenerationApplyResponse{
		Created: result.Created, Bound: result.Bound, Skipped: result.Skipped,
	}
}

type sessionInspectionResponse struct {
	Session sessionResponse        `json:"session"`
	Items   []sessionItemResponse  `json:"items"`
	Result  *sessionResultResponse `json:"result,omitempty"`
}

type sessionResponse struct {
	ID           uuid.UUID  `json:"id"`
	UserID       uuid.UUID  `json:"user_id"`
	ExamID       uuid.UUID  `json:"exam_id"`
	ExamYearID   *uuid.UUID `json:"exam_year_id,omitempty"`
	Kind         string     `json:"kind"`
	VariantID    *uuid.UUID `json:"variant_id,omitempty"`
	Status       string     `json:"status"`
	StartedAt    time.Time  `json:"started_at"`
	DeadlineAt   *time.Time `json:"deadline_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	ScorePrimary *float64   `json:"score_primary,omitempty"`
	PlanItemID   *uuid.UUID `json:"plan_item_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

type sessionItemResponse struct {
	ID        uuid.UUID             `json:"id"`
	SessionID uuid.UUID             `json:"session_id"`
	Position  int                   `json:"position"`
	TaskID    uuid.UUID             `json:"task_id"`
	MaxPoints float64               `json:"max_points"`
	Status    string                `json:"status"`
	Snapshot  learning.TaskSnapshot `json:"snapshot"`
	Answer    *answerResponse       `json:"answer,omitempty"`
}

type answerResponse struct {
	ID               uuid.UUID                 `json:"id"`
	SessionItemID    uuid.UUID                 `json:"session_item_id"`
	RawAnswer        string                    `json:"raw_answer"`
	NormalizedAnswer string                    `json:"normalized_answer"`
	Status           string                    `json:"status"`
	IsCorrect        *bool                     `json:"is_correct,omitempty"`
	AwardedPoints    float64                   `json:"awarded_points"`
	CheckKind        string                    `json:"check_kind"`
	CheckedAt        *time.Time                `json:"checked_at,omitempty"`
	Criteria         []learning.CriterionAward `json:"criteria"`
	ReviewComment    string                    `json:"review_comment"`
	Recommendations  string                    `json:"recommendations"`
	ReviewedAt       *time.Time                `json:"reviewed_at,omitempty"`
	CreatedAt        time.Time                 `json:"created_at"`
}

type sessionResultResponse struct {
	SessionID     uuid.UUID       `json:"session_id"`
	PrimaryScore  float64         `json:"primary_score"`
	MaxScore      float64         `json:"max_score"`
	TestScore     *int            `json:"test_score,omitempty"`
	Grade         *int            `json:"grade,omitempty"`
	Status        string          `json:"status"`
	ScaleSnapshot json.RawMessage `json:"scale_snapshot,omitempty"`
	Breakdown     json.RawMessage `json:"breakdown,omitempty"`
}

type sessionSummaryResponse struct {
	ID           uuid.UUID  `json:"id"`
	Kind         string     `json:"kind"`
	Status       string     `json:"status"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	ScorePrimary *float64   `json:"score_primary,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

func toSessionInspectionResponse(inspection *learning.SessionInspection) sessionInspectionResponse {
	response := sessionInspectionResponse{
		Session: sessionResponse{
			ID: inspection.Session.ID, UserID: inspection.Session.UserID,
			ExamID: inspection.Session.ExamID, ExamYearID: inspection.Session.ExamYearID,
			Kind: inspection.Session.Kind, VariantID: inspection.Session.VariantID,
			Status: string(inspection.Session.Status), StartedAt: inspection.Session.StartedAt,
			DeadlineAt: inspection.Session.DeadlineAt, FinishedAt: inspection.Session.FinishedAt,
			ScorePrimary: inspection.Session.ScorePrimary, PlanItemID: inspection.Session.PlanItemID,
			CreatedAt: inspection.Session.CreatedAt,
		},
		Items: make([]sessionItemResponse, 0, len(inspection.Items)),
	}
	for _, item := range inspection.Items {
		entry := sessionItemResponse{
			ID: item.Item.ID, SessionID: item.Item.SessionID, Position: item.Item.Position,
			TaskID: item.Item.TaskID, MaxPoints: item.Item.MaxPoints, Status: string(item.Item.Status),
			Snapshot: item.Snapshot,
		}
		if item.Answer != nil {
			answer := item.Answer
			entry.Answer = &answerResponse{
				ID: answer.ID, SessionItemID: answer.SessionItemID, RawAnswer: answer.RawAnswer,
				NormalizedAnswer: answer.NormalizedAnswer, Status: string(answer.Status),
				IsCorrect: answer.IsCorrect, AwardedPoints: answer.AwardedPoints,
				CheckKind: answer.CheckKind, CheckedAt: answer.CheckedAt, Criteria: answer.Criteria,
				ReviewComment: answer.ReviewComment, Recommendations: answer.Recommendations,
				ReviewedAt: answer.ReviewedAt, CreatedAt: answer.CreatedAt,
			}
		}
		response.Items = append(response.Items, entry)
	}
	if inspection.Result != nil {
		response.Result = &sessionResultResponse{
			SessionID: inspection.Result.SessionID, PrimaryScore: inspection.Result.PrimaryScore,
			MaxScore: inspection.Result.MaxScore, TestScore: inspection.Result.TestScore,
			Grade: inspection.Result.Grade, Status: string(inspection.Result.Status),
			ScaleSnapshot: inspection.Result.ScaleSnapshot, Breakdown: inspection.Result.Breakdown,
		}
	}

	return response
}

func toSessionSummaryResponses(items []learning.SessionSummary) []sessionSummaryResponse {
	response := make([]sessionSummaryResponse, 0, len(items))
	for _, item := range items {
		response = append(response, sessionSummaryResponse{
			ID: item.ID, Kind: item.Kind, Status: string(item.Status), StartedAt: item.StartedAt,
			FinishedAt: item.FinishedAt, ScorePrimary: item.ScorePrimary, CreatedAt: item.CreatedAt,
		})
	}

	return response
}

// MaxFopImportBytes — максимальный размер JSON-файла главы ФОП.
const MaxFopImportBytes int64 = 16 << 20

type fopColumnResponse struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type fopDocumentResponse struct {
	ID           uuid.UUID `json:"id"`
	OrderNumber  string    `json:"order_number"`
	OrderDate    string    `json:"order_date"`
	RevisionDate string    `json:"revision_date"`
	SourceFile   string    `json:"source_file"`
	SourceTitle  string    `json:"source_title"`
	TotalPages   int       `json:"total_pages"`
	GeneratedAt  *string   `json:"generated_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type fopChapterResponse struct {
	NodeID     uuid.UUID `json:"node_id"`
	DocumentID uuid.UUID `json:"document_id"`
	Code       string    `json:"code"`
	Title      string    `json:"title"`
	Heading    string    `json:"heading"`
	SourceID   string    `json:"source_id"`
	PageStart  int       `json:"page_start"`
	PageEnd    int       `json:"page_end"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type fopNodeResponse struct {
	ID             uuid.UUID           `json:"id"`
	DocumentID     uuid.UUID           `json:"document_id"`
	ParentID       *uuid.UUID          `json:"parent_id"`
	NodeType       string              `json:"node_type"`
	SourceID       string              `json:"source_id"`
	Code           string              `json:"code"`
	CodeOccurrence *int                `json:"code_occurrence"`
	OrderIndex     int                 `json:"order_index"`
	Heading        string              `json:"heading"`
	Title          string              `json:"title"`
	Text           string              `json:"text"`
	Kind           string              `json:"kind"`
	Caption        string              `json:"caption"`
	Columns        []fopColumnResponse `json:"columns"`
	PageStart      int                 `json:"page_start"`
	PageEnd        int                 `json:"page_end"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
}

type fopTableRowResponse struct {
	ID          uuid.UUID       `json:"id"`
	TableNodeID uuid.UUID       `json:"table_node_id"`
	ParentRowID *uuid.UUID      `json:"parent_row_id"`
	SourceID    string          `json:"source_id"`
	RowType     string          `json:"row_type"`
	Code        string          `json:"code"`
	Text        string          `json:"text"`
	Extra       json.RawMessage `json:"extra"`
	OrderIndex  int             `json:"order_index"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type fopChapterTreeResponse struct {
	Document fopDocumentResponse   `json:"document"`
	Chapter  fopChapterResponse    `json:"chapter"`
	Nodes    []fopNodeResponse     `json:"nodes"`
	Rows     []fopTableRowResponse `json:"rows"`
}

type fopDiffItemResponse struct {
	SourceID string   `json:"source_id"`
	Kind     string   `json:"kind"`
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Changes  []string `json:"changes,omitempty"`
}

type fopDiffResponse struct {
	AddedNodes   []fopDiffItemResponse `json:"added_nodes"`
	RemovedNodes []fopDiffItemResponse `json:"removed_nodes"`
	ChangedNodes []fopDiffItemResponse `json:"changed_nodes"`
	AddedRows    []fopDiffItemResponse `json:"added_rows"`
	RemovedRows  []fopDiffItemResponse `json:"removed_rows"`
	ChangedRows  []fopDiffItemResponse `json:"changed_rows"`
}

type fopImportPreviewResponse struct {
	SourceHash           string          `json:"source_hash"`
	OrderNumber          string          `json:"order_number"`
	OrderDate            string          `json:"order_date"`
	RevisionDate         string          `json:"revision_date"`
	SourceFile           string          `json:"source_file"`
	SourceTitle          string          `json:"source_title"`
	TotalPages           int             `json:"total_pages"`
	ChapterCode          string          `json:"chapter_code"`
	ChapterTitle         string          `json:"chapter_title"`
	NodeCount            int             `json:"node_count"`
	RowCount             int             `json:"row_count"`
	DocumentID           *uuid.UUID      `json:"document_id"`
	DocumentExists       bool            `json:"document_exists"`
	ChapterExists        bool            `json:"chapter_exists"`
	Unchanged            bool            `json:"unchanged"`
	RequiresConfirmation bool            `json:"requires_confirmation"`
	Diff                 fopDiffResponse `json:"diff"`
}

type fopImportResultResponse struct {
	DocumentID      uuid.UUID `json:"document_id"`
	ChapterNodeID   uuid.UUID `json:"chapter_node_id"`
	ChapterCode     string    `json:"chapter_code"`
	SourceHash      string    `json:"source_hash"`
	CreatedDocument bool      `json:"created_document"`
	CreatedChapter  bool      `json:"created_chapter"`
	Replaced        bool      `json:"replaced"`
	Unchanged       bool      `json:"unchanged"`
	Nodes           int       `json:"nodes"`
	Rows            int       `json:"rows"`
}

func toFopDocumentResponse(document content.FopDocument) fopDocumentResponse {
	response := fopDocumentResponse{
		ID: document.ID, OrderNumber: document.OrderNumber,
		OrderDate:    document.OrderDate.Format("2006-01-02"),
		RevisionDate: document.RevisionDate.Format("2006-01-02"),
		SourceFile:   document.SourceFile, SourceTitle: document.SourceTitle,
		TotalPages: document.TotalPages, CreatedAt: document.CreatedAt, UpdatedAt: document.UpdatedAt,
	}
	if document.GeneratedAt != nil {
		value := document.GeneratedAt.Format("2006-01-02")
		response.GeneratedAt = &value
	}

	return response
}

func toFopDocumentResponses(documents []content.FopDocument) []fopDocumentResponse {
	result := make([]fopDocumentResponse, 0, len(documents))
	for _, document := range documents {
		result = append(result, toFopDocumentResponse(document))
	}

	return result
}

func toFopChapterResponse(chapter content.FopChapter) fopChapterResponse {
	return fopChapterResponse{
		NodeID: chapter.NodeID, DocumentID: chapter.DocumentID, Code: chapter.Code,
		Title: chapter.Title, Heading: chapter.Heading, SourceID: chapter.SourceID,
		PageStart: chapter.PageStart, PageEnd: chapter.PageEnd, UpdatedAt: chapter.UpdatedAt,
	}
}

func toFopChapterResponses(chapters []content.FopChapter) []fopChapterResponse {
	result := make([]fopChapterResponse, 0, len(chapters))
	for _, chapter := range chapters {
		result = append(result, toFopChapterResponse(chapter))
	}

	return result
}

func toFopNodeResponse(node content.FopNode) fopNodeResponse {
	response := fopNodeResponse{
		ID: node.ID, DocumentID: node.DocumentID, ParentID: node.ParentID,
		NodeType: string(node.NodeType), SourceID: node.SourceID, Code: node.Code,
		CodeOccurrence: node.CodeOccurrence, OrderIndex: node.OrderIndex,
		Heading: node.Heading, Title: node.Title, Text: node.Text, Kind: string(node.Kind),
		Caption: node.Caption, Columns: make([]fopColumnResponse, 0, len(node.Columns)),
		PageStart: node.PageStart, PageEnd: node.PageEnd,
		CreatedAt: node.CreatedAt, UpdatedAt: node.UpdatedAt,
	}
	for _, column := range node.Columns {
		response.Columns = append(response.Columns, fopColumnResponse{Key: column.Key, Label: column.Label})
	}

	return response
}

func toFopNodeResponses(nodes []content.FopNode) []fopNodeResponse {
	result := make([]fopNodeResponse, 0, len(nodes))
	for _, node := range nodes {
		result = append(result, toFopNodeResponse(node))
	}

	return result
}

func toFopTableRowResponse(row content.FopTableRow) fopTableRowResponse {
	return fopTableRowResponse{
		ID: row.ID, TableNodeID: row.TableNodeID, ParentRowID: row.ParentRowID,
		SourceID: row.SourceID, RowType: string(row.RowType), Code: row.Code, Text: row.Text,
		Extra: row.Extra, OrderIndex: row.OrderIndex, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func toFopTableRowResponses(rows []content.FopTableRow) []fopTableRowResponse {
	result := make([]fopTableRowResponse, 0, len(rows))
	for _, row := range rows {
		result = append(result, toFopTableRowResponse(row))
	}

	return result
}

func toFopChapterTreeResponse(tree *content.FopChapterTree) fopChapterTreeResponse {
	return fopChapterTreeResponse{
		Document: toFopDocumentResponse(*tree.Document),
		Chapter:  toFopChapterResponse(*tree.Chapter),
		Nodes:    toFopNodeResponses(tree.Nodes),
		Rows:     toFopTableRowResponses(tree.Rows),
	}
}

func toFopDiffItemResponses(items []content.FopDiffItem) []fopDiffItemResponse {
	result := make([]fopDiffItemResponse, 0, len(items))
	for _, item := range items {
		changes := append([]string(nil), item.Changes...)
		result = append(result, fopDiffItemResponse{
			SourceID: item.SourceID, Kind: item.Kind, Code: item.Code, Title: item.Title, Changes: changes,
		})
	}

	return result
}

func toFopImportPreviewResponse(preview *content.FopImportPreview) fopImportPreviewResponse {
	return fopImportPreviewResponse{
		SourceHash:           hex.EncodeToString(preview.SourceHash),
		OrderNumber:          preview.Meta.OrderNumber,
		OrderDate:            preview.Meta.OrderDate.Format("2006-01-02"),
		RevisionDate:         preview.Meta.RevisionDate.Format("2006-01-02"),
		SourceFile:           preview.Meta.SourceFile,
		SourceTitle:          preview.Meta.SourceTitle,
		TotalPages:           preview.Meta.TotalPages,
		ChapterCode:          preview.Meta.ChapterCode,
		ChapterTitle:         preview.Meta.ChapterTitle,
		NodeCount:            preview.NodeCount,
		RowCount:             preview.RowCount,
		DocumentID:           preview.DocumentID,
		DocumentExists:       preview.DocumentExists,
		ChapterExists:        preview.ChapterExists,
		Unchanged:            preview.Unchanged,
		RequiresConfirmation: preview.RequiresConfirmation,
		Diff: fopDiffResponse{
			AddedNodes:   toFopDiffItemResponses(preview.Diff.AddedNodes),
			RemovedNodes: toFopDiffItemResponses(preview.Diff.RemovedNodes),
			ChangedNodes: toFopDiffItemResponses(preview.Diff.ChangedNodes),
			AddedRows:    toFopDiffItemResponses(preview.Diff.AddedRows),
			RemovedRows:  toFopDiffItemResponses(preview.Diff.RemovedRows),
			ChangedRows:  toFopDiffItemResponses(preview.Diff.ChangedRows),
		},
	}
}

func toFopImportResultResponse(result *content.FopImportResult) fopImportResultResponse {
	return fopImportResultResponse{
		DocumentID: result.DocumentID, ChapterNodeID: result.ChapterNodeID,
		ChapterCode: result.ChapterCode, SourceHash: hex.EncodeToString(result.SourceHash),
		CreatedDocument: result.CreatedDocument, CreatedChapter: result.CreatedChapter,
		Replaced: result.Replaced, Unchanged: result.Unchanged,
		Nodes: result.Nodes, Rows: result.Rows,
	}
}

// MaxKimFopImportBytes — максимальный размер JSON-файла связей КИМ и ФОП.
const MaxKimFopImportBytes int64 = 16 << 20

type kimFopLinkResponse struct {
	ID            uuid.UUID `json:"id"`
	KimNumber     int       `json:"kim_number"`
	ContentCode   string    `json:"content_code"`
	FopDocumentID uuid.UUID `json:"fop_document_id"`
}

type kimFopLinksViewResponse struct {
	ExamYearID  uuid.UUID            `json:"exam_year_id"`
	Year        int                  `json:"year"`
	Links       []kimFopLinkResponse `json:"links"`
	FopDocument *fopDocumentResponse `json:"fop_document"`
}

type kimFopLinkPairResponse struct {
	TaskNumber  int    `json:"task_number"`
	ContentCode string `json:"content_code"`
}

type kimFopImportErrorResponse struct {
	Index   *int   `json:"index,omitempty"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type kimFopPreviewResponse struct {
	ExamYearID  uuid.UUID                   `json:"exam_year_id"`
	SourceHash  string                      `json:"source_hash"`
	FopDocument *fopDocumentResponse        `json:"fop_document"`
	LinkCount   int                         `json:"link_count"`
	Pairs       []kimFopLinkPairResponse    `json:"pairs"`
	Added       []kimFopLinkPairResponse    `json:"added"`
	Removed     []kimFopLinkPairResponse    `json:"removed"`
	Unchanged   bool                        `json:"unchanged"`
	Errors      []kimFopImportErrorResponse `json:"errors"`
	CanApply    bool                        `json:"can_apply"`
}

type kimFopApplyResponse struct {
	ExamYearID  uuid.UUID            `json:"exam_year_id"`
	SourceHash  string               `json:"source_hash"`
	FopDocument *fopDocumentResponse `json:"fop_document"`
	LinkCount   int                  `json:"link_count"`
	Added       int                  `json:"added"`
	Removed     int                  `json:"removed"`
	Unchanged   bool                 `json:"unchanged"`
}

func toKimFopLinkResponse(element content.KimContentElement) kimFopLinkResponse {
	return kimFopLinkResponse{
		ID: element.ID, KimNumber: element.KimNumber,
		ContentCode: element.ContentCode, FopDocumentID: element.FopDocumentID,
	}
}

func toKimFopLinkResponses(elements []content.KimContentElement) []kimFopLinkResponse {
	result := make([]kimFopLinkResponse, 0, len(elements))
	for _, element := range elements {
		result = append(result, toKimFopLinkResponse(element))
	}

	return result
}

func toKimFopLinksViewResponse(view *content.KimFopLinksView) kimFopLinksViewResponse {
	response := kimFopLinksViewResponse{Links: []kimFopLinkResponse{}}
	if view == nil {
		return response
	}
	response.Links = toKimFopLinkResponses(view.Links)
	if view.ExamYear != nil {
		response.ExamYearID = view.ExamYear.ID
		response.Year = view.ExamYear.Year
	}
	if view.FopDocument != nil {
		document := toFopDocumentResponse(*view.FopDocument)
		response.FopDocument = &document
	}

	return response
}

func toKimFopLinkPairResponses(pairs []content.KimFopLinkPair) []kimFopLinkPairResponse {
	result := make([]kimFopLinkPairResponse, 0, len(pairs))
	for _, pair := range pairs {
		result = append(result, kimFopLinkPairResponse{TaskNumber: pair.TaskNumber, ContentCode: pair.ContentCode})
	}

	return result
}

func toKimFopImportErrorResponses(issues []content.KimFopImportError) []kimFopImportErrorResponse {
	result := make([]kimFopImportErrorResponse, 0, len(issues))
	for _, issue := range issues {
		var index *int
		if issue.Index != nil {
			value := *issue.Index
			index = &value
		}
		result = append(result, kimFopImportErrorResponse{
			Index: index, Field: issue.Field, Message: issue.Message,
		})
	}

	return result
}

func toKimFopPreviewResponse(preview *content.KimFopLinksPreview) kimFopPreviewResponse {
	response := kimFopPreviewResponse{
		ExamYearID: preview.ExamYearID,
		SourceHash: hex.EncodeToString(preview.SourceHash),
		LinkCount:  preview.LinkCount,
		Pairs:      toKimFopLinkPairResponses(preview.Pairs),
		Added:      toKimFopLinkPairResponses(preview.Added),
		Removed:    toKimFopLinkPairResponses(preview.Removed),
		Unchanged:  preview.Unchanged,
		Errors:     toKimFopImportErrorResponses(preview.Errors),
		CanApply:   len(preview.Errors) == 0 && preview.FopDocument != nil,
	}
	if preview.FopDocument != nil {
		document := toFopDocumentResponse(*preview.FopDocument)
		response.FopDocument = &document
	}

	return response
}

func toKimFopApplyResponse(result *content.KimFopLinksApplyResult) kimFopApplyResponse {
	response := kimFopApplyResponse{
		ExamYearID: result.ExamYearID,
		SourceHash: hex.EncodeToString(result.SourceHash),
		LinkCount:  result.LinkCount,
		Added:      len(result.Added),
		Removed:    len(result.Removed),
		Unchanged:  result.Unchanged,
	}
	if result.FopDocument != nil {
		document := toFopDocumentResponse(*result.FopDocument)
		response.FopDocument = &document
	}

	return response
}
