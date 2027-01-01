package data

import (
	"context"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID           int              `json:"id"`
	Email        string           `json:"email"`
	PasswordHash []byte           `json:"-"`
	Role         string           `json:"role"`
	Teams        []TeamMembership `json:"teams"`
}

type CreateUserParams struct {
	Email        string
	PasswordHash []byte
}

type Team struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Membership struct {
	UserID    int
	TeamID    int
	Role      string
	CreatedAt time.Time
}

type NotebookRevision struct {
	ID            int       `json:"id"`
	NotebookID    int       `json:"notebookId"`
	AuthorID      int       `json:"authorId"`
	Title         string    `json:"title"`
	Body          string    `json:"body"`
	Status        string    `json:"status"`
	ReviewNote    string    `json:"reviewNote"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	AuthorEmail   string    `json:"authorEmail"`
	ReviewerEmail string    `json:"reviewerEmail"`
	NotebookTitle string    `json:"notebookTitle"`
	NotebookSlug  string    `json:"notebookSlug"`
	TeamName      string    `json:"teamName"`
	VersionNumber int       `json:"versionNumber"`
	Tags          []string  `json:"tags"`
	Message       string    `json:"message"`
}

type Tag struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type AuditEvent struct {
	ID         int       `json:"id"`
	ActorID    int       `json:"actorId"`
	EventType  string    `json:"eventType"`
	EntityType string    `json:"entityType"`
	EntityID   int       `json:"entityId"`
	CreatedAt  time.Time `json:"createdAt"`
	ActorEmail string    `json:"actorEmail"`
	Details    string    `json:"details"`
}

type ModerationFlag struct {
	ID              int        `json:"id"`
	NotebookID      int        `json:"notebookId"`
	ModeratorID     int        `json:"moderatorId"`
	Reason          string     `json:"reason"`
	ResolvedAt      *time.Time `json:"resolvedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
	NotebookTitle   string     `json:"notebookTitle"`
	NotebookSlug    string     `json:"notebookSlug"`
	ReporterEmail   string     `json:"reporterEmail"`
	ResolvedByEmail string     `json:"resolvedByEmail"`
	ResolutionNote  string     `json:"resolutionNote"`
	ResolvedBy      int        `json:"resolvedBy"`
}

type NotebookTag struct {
	NotebookID int
	TagID      int
}

type UserStore interface {
	GetUserByEmail(ctx context.Context, email string) (User, error)
	GetUser(ctx context.Context, id int) (User, error)
	CheckPassword(user User, password string) bool
	ListTeams(context.Context) ([]Team, error)
	GetTeam(context.Context, int) (Team, error)
	CreateTeamTx(context.Context, User, string) (int, error)
	ListTeamsWithMembers(context.Context) ([]TeamWithMembers, error)
	OnboardMemberTx(context.Context, User, CreateUserParams, int, string) (int, error)
	ListNotebooks(context.Context, User, NotebookFilter) ([]Notebook, error)
	SearchNotebooks(context.Context, User, NotebookFilter) ([]Notebook, error)
	GetNotebook(context.Context, int) (Notebook, error)
	GetRevision(context.Context, int) (NotebookRevision, error)
	WroteRevision(ctx context.Context, userID, revisionID int) (bool, error)
	ListNotebookRevisions(context.Context, int) ([]NotebookRevision, error)
	CreateDraftTx(context.Context, User, CreateDraftParams) (int, error)
	UpdateDraftTx(context.Context, User, UpdateDraftParams) (int, error)
	StartNewDraftTx(context.Context, int, User, int, string, string) (int, error)
	SubmitRevisionTx(context.Context, int, User, string) error
	ApproveRevisionTx(context.Context, int, User, string) error
	RejectRevisionTx(context.Context, int, User, string) error
	DeleteNotebookTx(context.Context, int, User) error
	ListSubmittedRevisions(context.Context, User) ([]NotebookRevision, error)
	CreateModerationFlagTx(context.Context, int, User, string) (int, error)
	ListModerationFlags(context.Context, User, string) ([]ModerationFlag, error)
	ResolveModerationFlagTx(context.Context, int, User, string) error
	InsertAuditLog(context.Context, InsertAuditLogParams) error
	ListAuditEvents(context.Context, AuditFilter) (AuditPage, error)
	GetDashboardSummary(context.Context, User) (DashboardSummary, error)
}

type Notebook struct {
	ID                         int       `json:"id"`
	TeamID                     int       `json:"teamId"`
	Title                      string    `json:"title"`
	Content                    string    `json:"content"`
	Slug                       string    `json:"slug"`
	Visibility                 string    `json:"visibility"`
	IsPublished                bool      `json:"isPublished"`
	CurrentPublishedRevisionID int       `json:"currentPublishedRevisionId"`
	CreatedAt                  time.Time `json:"createdAt"`
	UpdatedAt                  time.Time `json:"updatedAt"`
	OwnerID                    int       `json:"ownerId"`
	LatestRevisionID           int       `json:"latestRevisionId"`
	OpenFlagCount              int       `json:"openFlagCount"`
	OwnerEmail                 string    `json:"ownerEmail"`
	TeamName                   string    `json:"teamName"`
	LatestStatus               string    `json:"latestStatus"`
	Tags                       []Tag     `json:"tags"`
}

type CreateNotebookRevisionParams struct {
	DocumentID int
	AuthorID   int
	Title      string
	Body       string
	Status     string
}

type CreateDraftParams struct {
	AuthorID   int
	Title      string
	Slug       string
	Visibility string
	Body       string
	TeamID     int
	Tags       []string
}

type UpdateDraftParams struct {
	NotebookID int
	AuthorID   int
	Title      string
	Body       string
	Tags       []string
}

type InsertAuditLogParams struct {
	UserID     int
	Action     string
	EntityType string
	EntityID   int
	Details    map[string]any
}

type UpdateRevisionStatusParams struct {
	ID     int
	Status string
}

var (
	ErrNotFound             = errors.New("not found")
	ErrForbidden            = errors.New("forbidden")
	ErrInvalidTransition    = errors.New("invalid transition")
	ErrSelfApproval         = errors.New("cannot review own revision")
	ErrDuplicateEmail       = errors.New("duplicate email")
	ErrDuplicateTeam        = errors.New("duplicate team")
	ErrDuplicateSlug        = errors.New("duplicate slug")
	ErrActiveRevisionExists = errors.New("active revision exists")
)

func HashPassword(password string) ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte(password), 12)
}

func DummyPasswordCompare(password string) {
	const hash = "$2a$12$JfOUwKp0Qmch66k.Shzpj.Ufx3hBDWqilpqq2YYvNU9lWXyZlX5ba"
	_ = bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}

type TeamMembership struct {
	TeamID   int    `json:"teamId"`
	TeamName string `json:"teamName"`
	Role     string `json:"role"`
}

type TeamMember struct {
	UserID int    `json:"userId"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

type TeamWithMembers struct {
	Team
	Members []TeamMember `json:"members"`
}

type AuditFilter struct {
	ActorID    int
	EntityID   int
	Limit      int
	Offset     int
	EventType  string
	EntityType string
	Query      string
}

type AuditPage struct {
	Events []AuditEvent `json:"events"`
	Total  int          `json:"total"`
}

type NotebookFilter struct {
	Query      string
	Status     string
	Visibility string
	Tag        string
	TeamID     int
}

type DashboardSummary struct {
	TotalNotebooks     int                `json:"totalNotebooks"`
	PublishedNotebooks int                `json:"publishedNotebooks"`
	DraftCount         int                `json:"draftCount"`
	SubmittedCount     int                `json:"submittedCount"`
	OpenFlagCount      int                `json:"openFlagCount"`
	RecentRevisions    []NotebookRevision `json:"recentRevisions"`
	RecentEvents       []AuditEvent       `json:"recentEvents"`
}

func (u User) HasTeam(id int) bool {
	for _, m := range u.Teams {
		if m.TeamID == id {
			return true
		}
	}
	return false
}

func (u User) TeamIDs() []int {
	ids := make([]int, 0, len(u.Teams))
	for _, m := range u.Teams {
		ids = append(ids, m.TeamID)
	}
	return ids
}

// CanEditNotebook reports whether the user may change the notebook and see its unfinished drafts.
func (u User) CanEditNotebook(n Notebook) bool {
	return u.Role == "admin" || (u.ID > 0 && n.OwnerID == u.ID)
}

// CanSeeLatest reports whether the user may see the newest revision, not only the published one.
func (u User) CanSeeLatest(n Notebook) bool {
	return u.CanEditNotebook(n) || (n.LatestStatus == "submitted" && u.CanReviewTeam(n.TeamID, n.Visibility))
}

// CanViewNotebook must allow the same notebooks as visibleSQL.
func (u User) CanViewNotebook(n Notebook) bool {
	switch {
	case u.Role == "admin":
		return true
	case n.Visibility == "private":
		return u.CanEditNotebook(n)
	case n.Visibility == "public" || (n.Visibility == "team" && u.HasTeam(n.TeamID)):
		return n.IsPublished || u.CanSeeLatest(n)
	}
	return false
}

// ForViewer hides the state of unfinished work from people who only see the published version.
func (n Notebook) ForViewer(u User) Notebook {
	if !u.CanSeeLatest(n) {
		n.LatestStatus, n.LatestRevisionID = "approved", n.CurrentPublishedRevisionID
	}
	return n
}

func (u User) CanReviewTeam(id int, visibility string) bool {
	if u.Role == "admin" {
		return true
	}
	if visibility == "public" {
		return u.Role == "reviewer"
	}
	if visibility == "team" {
		for _, m := range u.Teams {
			if m.TeamID == id && m.Role == "reviewer" {
				return true
			}
		}
	}
	return false
}
