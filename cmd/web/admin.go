package main

import (
	"net/http"
	"strings"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/SShogun/ControlPlane/internal/validator"
)

type teamOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// getTeams lists the teams the user may file a notebook under.
func (app *Application) getTeams(w http.ResponseWriter, r *http.Request) error {
	user := contextGetUser(r.Context())
	options := []teamOption{}
	if user.Role == "admin" {
		teams, err := app.store.ListTeams(r.Context())
		if err != nil {
			return err
		}
		for _, team := range teams {
			options = append(options, teamOption{team.ID, team.Name})
		}
	} else {
		for _, team := range user.Teams {
			options = append(options, teamOption{team.TeamID, team.TeamName})
		}
	}
	app.writeJSON(w, http.StatusOK, map[string]any{"teams": options})
	return nil
}

func (app *Application) getTeamRosters(w http.ResponseWriter, r *http.Request) error {
	teams, err := app.store.ListTeamsWithMembers(r.Context())
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, map[string]any{"teams": teams})
	return nil
}

func (app *Application) createTeam(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	var v validator.Validator
	v.Check(validator.NotBlank(input.Name) && validator.MaxChars(input.Name, 80), "name", "Name needs 1 to 80 characters.")
	if err := invalid(&v); err != nil {
		return err
	}
	id, err := app.store.CreateTeamTx(r.Context(), *contextGetUser(r.Context()), strings.TrimSpace(input.Name))
	if err != nil {
		return err
	}
	app.countEvent("team_created")
	app.writeJSON(w, http.StatusCreated, map[string]int{"id": id})
	return nil
}

func (app *Application) onboardMember(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		TeamID   int    `json:"teamId"`
		Role     string `json:"role"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	var v validator.Validator
	v.Check(validator.Matches(input.Email, validator.EmailRX), "email", "Enter a valid email address.")
	v.Check(validator.MinChars(input.Password, 8), "password", "Password must be at least 8 characters.")
	v.Check(validator.MaxBytes(input.Password, maxPasswordBytes), "password", "Password must be at most 72 bytes.")
	v.Check(input.TeamID > 0, "teamId", "Choose a team.")
	v.Check(input.Role == "member" || input.Role == "reviewer", "role", "Role must be member or reviewer.")
	if err := invalid(&v); err != nil {
		return err
	}
	hash, err := data.HashPassword(input.Password)
	if err != nil {
		return err
	}
	id, err := app.store.OnboardMemberTx(r.Context(), *contextGetUser(r.Context()),
		data.CreateUserParams{Email: input.Email, PasswordHash: hash}, input.TeamID, input.Role)
	if err != nil {
		return err
	}
	app.countEvent("member_onboarded")
	app.writeJSON(w, http.StatusCreated, map[string]int{"id": id})
	return nil
}

func (app *Application) getAuditLog(w http.ResponseWriter, r *http.Request) error {
	limit, err := queryInt(r, "limit", 50, 1, 100)
	if err != nil {
		return err
	}
	offset, err := queryInt(r, "offset", 0, 0, 1<<31)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	page, err := app.store.ListAuditEvents(r.Context(), data.AuditFilter{
		EventType: query.Get("event_type"), EntityType: query.Get("entity_type"), Query: query.Get("q"), Limit: limit, Offset: offset,
	})
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, page)
	return nil
}
