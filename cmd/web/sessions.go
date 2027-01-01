package main

import (
	"errors"
	"net/http"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/SShogun/ControlPlane/internal/validator"
	"github.com/gorilla/csrf"
)

// maxPasswordBytes is where bcrypt stops reading.
const maxPasswordBytes = 72

func (app *Application) getMeta(w http.ResponseWriter, r *http.Request) error {
	app.writeJSON(w, http.StatusOK, map[string]any{
		"csrfToken": csrf.Token(r),
		"demoMode":  app.config.DemoMode,
		"env":       app.config.State,
	})
	return nil
}

func (app *Application) getMe(w http.ResponseWriter, r *http.Request) error {
	app.writeJSON(w, http.StatusOK, map[string]any{"user": contextGetUser(r.Context())})
	return nil
}

func (app *Application) login(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	user, err := app.checkCredentials(r, input.Email, input.Password)
	if err != nil {
		return err
	}
	if err := app.sessionManager.RenewToken(r.Context()); err != nil {
		return err
	}
	app.sessionManager.Put(r.Context(), "userID", user.ID)
	app.logAuditEvent(r, user.ID, "user_login", "user", user.ID, nil)
	app.writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrfToken": csrf.Token(r)})
	return nil
}

// checkCredentials takes as long for an unknown address as for a wrong password, so neither can be told apart.
func (app *Application) checkCredentials(r *http.Request, email, password string) (data.User, error) {
	refused := &apiError{status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "Email or password is incorrect."}
	user, err := app.store.GetUserByEmail(r.Context(), email)
	if err != nil && !errors.Is(err, data.ErrNotFound) {
		return data.User{}, err
	}
	if err != nil || !validator.MaxBytes(password, maxPasswordBytes) {
		data.DummyPasswordCompare(password)
		return data.User{}, refused
	}
	if !app.store.CheckPassword(user, password) {
		return data.User{}, refused
	}
	return user, nil
}

func (app *Application) apiLogout(w http.ResponseWriter, r *http.Request) error {
	user := contextGetUser(r.Context())
	app.logAuditEvent(r, user.ID, "user_logout", "user", user.ID, nil)
	if err := app.sessionManager.Destroy(r.Context()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
