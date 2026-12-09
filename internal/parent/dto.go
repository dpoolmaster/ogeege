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

// NotificationView содержит данные уведомления для шаблона родителя.
type NotificationView struct {
	ID        string
	Title     string
	Body      string
	Link      string
	CreatedAt string
	Unread    bool
}

// CabinetPageData содержит данные кабинета родителя.
type CabinetPageData struct {
	Brand         string
	Children      []ChildSummary
	Notifications []NotificationView
	Unread        int
	CSRF          string
	Email         string
	Message       string
	Error         string
	FieldErr      string
}

// ChildPageData содержит данные страницы прогресса ребёнка.
type ChildPageData struct {
	Brand    string
	Child    *ChildProgress
	Settings *ReportSettings
	State    string
	Message  string
	CSRF     string
}

// InvitePageData содержит данные публичной страницы приглашения.
type InvitePageData struct {
	Brand         string
	Token         string
	State         string
	Message       string
	CSRF          string
	Authenticated bool
	CanAccept     bool
}
