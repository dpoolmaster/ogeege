package parent

type createInviteRequest struct {
	Email string `json:"email" form:"email"`
}

type acceptInviteRequest struct {
	Token string `json:"token" form:"token"`
}

type updateReportsRequest struct {
	LinkID      string `json:"link_id" form:"link_id"`
	WeeklyEmail bool   `json:"weekly_email" form:"weekly_email"`
}

// CabinetPageData содержит данные кабинета родителя.
type CabinetPageData struct {
	Brand    string
	Children []ChildSummary
	Email    string
	Message  string
	Error    string
	FieldErr string
}

// ChildPageData содержит данные страницы прогресса ребёнка.
type ChildPageData struct {
	Brand    string
	Child    *ChildProgress
	Settings *ReportSettings
	State    string
	Message  string
}

// InvitePageData содержит данные публичной страницы приглашения.
type InvitePageData struct {
	Brand         string
	Token         string
	State         string
	Message       string
	Authenticated bool
	CanAccept     bool
}
