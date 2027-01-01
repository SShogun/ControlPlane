package data

import (
	"context"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID           int
	Email        string
	PasswordHash []byte
	Role         string
	Teams        []TeamMembership
}

type CreateUserParams struct {
	Email        string
	PasswordHash []byte
}

type Team struct {
	ID        int
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Membership struct {
	UserID    int
	TeamID    int
	Role      string
	CreatedAt time.Time
}

type NotebookRevision struct {
	ID            int
	NotebookID    int
	AuthorID      int
	Title         string
	Body          string
	Status        string
	ReviewNote    string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	AuthorEmail   string
	ReviewerEmail string
	NotebookTitle string
	NotebookSlug  string
	TeamName      string
	VersionNumber int
}

type Tag struct {
	ID        int
	Name      string
	CreatedAt time.Time
}

type AuditEvent struct {
	ID         int
	ActorID    int
	EventType  string
	EntityType string
	EntityID   int
	CreatedAt  time.Time
	ActorEmail string
	Details    string
}

type ModerationFlag struct {
	ID              int
	NotebookID      int
	ModeratorID     int
	Reason          string
	ResolvedAt      *time.Time
	CreatedAt       time.Time
	NotebookTitle   string
	NotebookSlug    string
	ReporterEmail   string
	ResolvedByEmail string
	ResolutionNote  string
	ResolvedBy      int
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
	ID                         int
	TeamID                     int
	Title                      string
	Content                    string
	Slug                       string
	Visibility                 string
	IsPublished                bool
	CurrentPublishedRevisionID int
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
	OwnerID                    int
	LatestRevisionID           int
	OpenFlagCount              int
	OwnerEmail                 string
	TeamName                   string
	LatestStatus               string
	Tags                       []Tag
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
	TeamID   int
	TeamName string
	Role     string
}

type TeamMember struct {
	UserID int
	Email  string
	Role   string
}

type TeamWithMembers struct {
	Team
	Members []TeamMember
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
	Events []AuditEvent
	Total  int
}

type NotebookFilter struct {
	Query      string
	Status     string
	Visibility string
	Tag        string
	TeamID     int
}

type DashboardSummary struct {
	TotalNotebooks     int
	PublishedNotebooks int
	DraftCount         int
	SubmittedCount     int
	OpenFlagCount      int
	RecentRevisions    []NotebookRevision
	RecentEvents       []AuditEvent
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

func (u User) CanViewNotebook(n Notebook) bool {
	return u.Role == "admin" || n.Visibility == "public" ||
		(n.Visibility == "team" && u.HasTeam(n.TeamID)) ||
		(n.Visibility == "private" && u.ID > 0 && n.OwnerID == u.ID)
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
