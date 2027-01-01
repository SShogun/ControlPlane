package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/alexedwards/scs/pgxstore"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const testPassword = "correct horse"

// apiServer is the real application on a real database, in a schema of its own.
type apiServer struct {
	*testing.T
	pool    *pgxpool.Pool
	handler http.Handler
	clients int
}

type object = map[string]any

func TestAPIAuthorizationMatrixAndSecurity(t *testing.T) {
	pool := newAPIDatabase(t)
	for name, test := range map[string]func(*apiServer){
		"anonymous visitors are refused":            testAPIAnonymous,
		"login and logout":                          testAPILogin,
		"login hides which part was wrong":          testAPILoginFailures,
		"changes need a CSRF token":                 testAPICSRF,
		"bodies are read strictly":                  testAPIStrictBodies,
		"notebooks are seen by the right people":    testAPIVisibility,
		"new drafts stay out of the live notebook":  testAPIDraftIsolation,
		"team drafts need membership":               testAPICreate,
		"only owner and admin edit":                 testAPIEdit,
		"rollback copies an old revision":           testAPIRollback,
		"delete rules":                              testAPIDelete,
		"reviews stay in scope":                     testAPIReviews,
		"nobody reviews their own work":             testAPISelfReview,
		"an editor cannot approve their edit":       testAPIEditorReview,
		"reviewers learn nothing about drafts":      testAPIDraftSecrecy,
		"tags go live with their version":           testAPITags,
		"hidden notebooks cannot be flagged":        testAPIFlags,
		"team list depends on the role":             testAPITeams,
		"only admins manage teams and read history": testAPIAdmin,
	} {
		t.Run(name, func(t *testing.T) { test(newAPIServer(t, pool)) })
	}
}

func newAPIDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://testuser:testpass@localhost:5433/controlplane_test?sslmode=disable"
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = "api_test"
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	scripts := []string{"DROP SCHEMA IF EXISTS api_test CASCADE; CREATE SCHEMA api_test"}
	files, err := fs.Glob(os.DirFS("../../migrations"), "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, file := range files {
		script, err := os.ReadFile(filepath.Join("../../migrations", file))
		if err != nil {
			t.Fatal(err)
		}
		scripts = append(scripts, string(script))
	}
	for _, script := range scripts {
		if _, err := pool.Exec(t.Context(), script); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

// newAPIServer starts with empty tables and these people: alice is the admin, bob reviews and charlie
// works in Engineering, rita reviews and diana works in Operations.
func newAPIServer(t *testing.T, pool *pgxpool.Pool) *apiServer {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	s := &apiServer{T: t, pool: pool}
	s.exec(`TRUNCATE users, teams, notebooks, audit_events, sessions, tags RESTART IDENTITY CASCADE`)
	s.exec(`INSERT INTO teams(name) VALUES ('Engineering'), ('Operations')`)
	s.exec(`INSERT INTO users(email, password_hash) SELECT name || '@example.com', $1
		FROM UNNEST(ARRAY['alice', 'bob', 'charlie', 'diana', 'rita']) WITH ORDINALITY AS u(name, n) ORDER BY n`, hash)
	s.exec(`INSERT INTO memberships(user_id, team_id, role)
		VALUES (1, 1, 'admin'), (2, 1, 'reviewer'), (3, 1, 'member'), (4, 2, 'member'), (5, 2, 'reviewer')`)

	app := newTestApplication()
	app.store = &data.PgxStore{DB: pool}
	app.sessionManager.Store = pgxstore.NewWithCleanupInterval(pool, 0)
	s.handler = app.routes()
	return s
}

func (s *apiServer) exec(sql string, args ...any) {
	s.Helper()
	if _, err := s.pool.Exec(s.Context(), sql, args...); err != nil {
		s.Fatal(err)
	}
}

func (s *apiServer) count(sql string, args ...any) (n int) {
	s.Helper()
	if err := s.pool.QueryRow(s.Context(), sql, args...).Scan(&n); err != nil {
		s.Fatal(err)
	}
	return n
}

// client is one browser: it keeps its cookies and CSRF token, and has an address of its own.
type client struct {
	*apiServer
	address string
	token   string
	cookies map[string]*http.Cookie
}

func (s *apiServer) visitor() *client {
	s.Helper()
	s.clients++
	c := &client{apiServer: s, address: fmt.Sprintf("192.0.2.%d:1000", s.clients), cookies: map[string]*http.Cookie{}}
	c.token = c.want(http.StatusOK, "GET", "/meta", nil)["csrfToken"].(string)
	return c
}

func (s *apiServer) as(name string) *client {
	s.Helper()
	c := s.visitor()
	c.want(http.StatusOK, "POST", "/auth/login", object{"email": name + "@example.com", "password": testPassword})
	return c
}

func (c *client) send(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	r.RemoteAddr = c.address
	r.Header.Set("X-CSRF-Token", c.token)
	for _, cookie := range c.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		c.cookies[cookie.Name] = cookie
	}
	return w
}

// want sends the request, checks the status and returns the JSON answer.
func (c *client) want(status int, method, path string, body any) object {
	c.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		c.Fatal(err)
	}
	w := c.send(method, path, string(encoded))
	if w.Code != status {
		c.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	answer := object{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
			c.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return answer
}

func (c *client) wantError(status int, code, method, path string, body any) object {
	c.Helper()
	answer := c.want(status, method, path, body)
	if answer["error"] != code {
		c.Fatalf("%s %s: got error %v, want %s", method, path, answer["error"], code)
	}
	return answer
}

func (c *client) draft(visibility string, teamID int) string {
	c.Helper()
	slug := fmt.Sprintf("%s-%d", visibility, c.count("SELECT COUNT(*) FROM notebooks"))
	answer := c.want(http.StatusCreated, "POST", "/notebooks", object{
		"title": "Restart guide", "slug": slug, "visibility": visibility, "teamId": teamID, "body": "first text", "tags": []string{"ops"},
	})
	return fmt.Sprintf("/notebooks/%v", answer["id"])
}

// submit hands the draft in and returns the address of its review.
func (c *client) submit(notebook string) string {
	c.Helper()
	c.want(http.StatusNoContent, "POST", notebook+"/submit", object{"message": "ready"})
	return fmt.Sprintf("/approvals/%v", c.want(http.StatusOK, "GET", notebook, nil)["notebook"].(object)["latestRevisionId"])
}

func (c *client) publish(visibility string, teamID int) string {
	c.Helper()
	notebook := c.draft(visibility, teamID)
	c.as("alice").want(http.StatusNoContent, "POST", c.submit(notebook)+"/approve", object{"note": "good"})
	return notebook
}

func testAPIAnonymous(s *apiServer) {
	visitor := s.visitor()
	for _, path := range []string{"/auth/me", "/dashboard", "/notebooks", "/notebooks/1", "/approvals", "/moderation/flags", "/teams", "/admin/teams", "/admin/audit"} {
		visitor.wantError(http.StatusUnauthorized, "unauthorized", "GET", path, nil)
	}
	visitor.wantError(http.StatusNotFound, "not_found", "GET", "/nothing-here", nil)
	for _, id := range []string{"0", "-1", "abc", "99999999999999999999"} {
		s.as("alice").wantError(http.StatusNotFound, "not_found", "GET", "/notebooks/"+id, nil)
	}
}

func testAPILogin(s *apiServer) {
	c := s.visitor()
	answer := c.want(http.StatusOK, "POST", "/auth/login", object{"email": " Charlie@Example.com ", "password": testPassword})
	user := answer["user"].(object)
	if _, leaked := user["passwordHash"]; leaked || user["email"] != "charlie@example.com" || user["role"] != "member" {
		s.Fatalf("unexpected user: %v", user)
	}
	if answer["csrfToken"] == "" {
		s.Fatal("login returned no CSRF token")
	}
	c.want(http.StatusOK, "GET", "/auth/me", nil)
	c.want(http.StatusNoContent, "POST", "/auth/logout", nil)
	c.want(http.StatusUnauthorized, "GET", "/auth/me", nil)
	if n := s.count("SELECT COUNT(*) FROM audit_events WHERE event_type IN ('user_login', 'user_logout') AND actor_id = 3"); n != 2 {
		s.Fatalf("got %d login and logout events, want 2", n)
	}
}

func testAPILoginFailures(s *apiServer) {
	c := s.visitor()
	for _, login := range []object{
		{"email": "charlie@example.com", "password": "wrong"},
		{"email": "nobody@example.com", "password": testPassword},
		{"email": "charlie@example.com", "password": strings.Repeat("x", 73)},
	} {
		c.wantError(http.StatusUnauthorized, "invalid_credentials", "POST", "/auth/login", login)
	}
	wrong := object{"email": "charlie@example.com", "password": "wrong"}
	c.want(http.StatusUnauthorized, "POST", "/auth/login", wrong)
	c.want(http.StatusUnauthorized, "POST", "/auth/login", wrong)
	c.wantError(http.StatusTooManyRequests, "rate_limited", "POST", "/auth/login", wrong)
}

func testAPICSRF(s *apiServer) {
	c := s.as("charlie")
	token := c.token
	for _, bad := range []string{"", "made-up"} {
		c.token = bad
		answer := c.wantError(http.StatusForbidden, "invalid_csrf_token", "POST", "/notebooks", object{})
		if strings.Contains(fmt.Sprint(answer), "CSRF token") {
			s.Fatalf("the answer explains the failure: %v", answer)
		}
	}
	c.token = token
	c.draft("private", 1)
}

func testAPIStrictBodies(s *apiServer) {
	c := s.as("charlie")
	for name, tc := range map[string]struct {
		body   string
		status int
	}{
		"unknown field": {`{"title":"a","owner":1}`, http.StatusBadRequest},
		"second value":  {`{"title":"a"} {}`, http.StatusBadRequest},
		"not JSON":      {`title=a`, http.StatusBadRequest},
		"empty":         {``, http.StatusBadRequest},
		"too large":     {`{"body":"` + string(bytes.Repeat([]byte("a"), maxJSONBody)) + `"}`, http.StatusRequestEntityTooLarge},
		"missing title": {`{"slug":"a","visibility":"private"}`, http.StatusUnprocessableEntity},
		"long title":    {`{"slug":"a","visibility":"private","title":"` + strings.Repeat("a", 201) + `"}`, http.StatusUnprocessableEntity},
		"long body":     {`{"slug":"a","visibility":"private","title":"a","body":"` + strings.Repeat("a", 50_001) + `"}`, http.StatusUnprocessableEntity},
	} {
		if w := c.send("POST", "/notebooks", tc.body); w.Code != tc.status {
			s.Errorf("%s: got %d, want %d", name, w.Code, tc.status)
		}
	}
	fields := c.wantError(http.StatusUnprocessableEntity, "validation_failed", "POST", "/notebooks", object{"slug": "Bad Slug"})["fields"].(object)
	for _, field := range []string{"title", "slug", "visibility"} {
		if fields[field] == nil {
			s.Errorf("no message for %s", field)
		}
	}
}

func testAPIVisibility(s *apiServer) {
	charlie := s.as("charlie")
	everyone := map[string]*client{"alice": s.as("alice"), "bob": s.as("bob"), "charlie": charlie, "diana": s.as("diana"), "rita": s.as("rita")}
	for _, tc := range []struct {
		name     string
		notebook string
		visible  string
	}{
		{"public draft", charlie.draft("public", 0), "alice charlie"},
		{"team draft", charlie.draft("team", 1), "alice charlie"},
		{"private draft", charlie.draft("private", 1), "alice charlie"},
		{"public live", charlie.publish("public", 0), "alice bob charlie diana rita"},
		{"team live", charlie.publish("team", 1), "alice bob charlie"},
		{"private live", charlie.publish("private", 1), "alice charlie"},
	} {
		for name, person := range everyone {
			status := http.StatusNotFound
			if strings.Contains(tc.visible, name) {
				status = http.StatusOK
			}
			person.want(status, "GET", tc.notebook, nil)
			person.want(status, "GET", tc.notebook+"/revisions", nil)
			for _, query := range []string{"", "?q=restart"} {
				if listed := person.lists(query, tc.notebook); listed != (status == http.StatusOK) {
					s.Errorf("%s in the list of %s with %q: got %v", tc.name, name, query, listed)
				}
			}
		}
	}
}

func (c *client) lists(query, notebook string) bool {
	c.Helper()
	for _, n := range c.want(http.StatusOK, "GET", "/notebooks"+query, nil)["notebooks"].([]any) {
		if fmt.Sprintf("/notebooks/%v", n.(object)["id"]) == notebook {
			return true
		}
	}
	return false
}

func testAPIDraftIsolation(s *apiServer) {
	charlie, bob, diana := s.as("charlie"), s.as("bob"), s.as("diana")
	notebook := charlie.publish("public", 0)
	charlie.want(http.StatusCreated, "POST", notebook+"/revise", object{})
	charlie.want(http.StatusOK, "PUT", notebook+"/draft", object{"title": "Secret plan", "body": "half finished", "tags": []string{}})

	sees := func(c *client, want bool) {
		s.Helper()
		detail := fmt.Sprint(c.want(http.StatusOK, "GET", notebook, nil), c.want(http.StatusOK, "GET", notebook+"/revisions", nil))
		if !strings.Contains(detail, "first text") {
			s.Error("the live text is missing")
		}
		if got := strings.Contains(detail, "half finished"); got != want {
			s.Errorf("sees the new text: got %v, want %v", got, want)
		}
	}
	sees(charlie, true)
	sees(bob, false)
	sees(diana, false)

	charlie.submit(notebook)
	sees(bob, true)
	sees(diana, false)
}

func testAPICreate(s *apiServer) {
	charlie := s.as("charlie")
	body := object{"title": "Guide", "slug": "guide", "visibility": "team", "teamId": 2, "body": "", "tags": []string{}}
	charlie.wantError(http.StatusForbidden, "forbidden", "POST", "/notebooks", body)
	s.as("alice").want(http.StatusCreated, "POST", "/notebooks", body)
	body["teamId"] = 1
	charlie.wantError(http.StatusConflict, "duplicate_slug", "POST", "/notebooks", body)
	body["slug"] = "another"
	charlie.want(http.StatusCreated, "POST", "/notebooks", body)
	body["teamId"] = 0
	charlie.want(http.StatusUnprocessableEntity, "POST", "/notebooks", body)
	body["teamId"], body["slug"] = 99, "third"
	s.as("alice").want(http.StatusNotFound, "POST", "/notebooks", body)
}

func testAPIEdit(s *apiServer) {
	charlie, bob := s.as("charlie"), s.as("bob")
	notebook := charlie.publish("team", 1)
	edit := object{"title": "New", "body": "new", "tags": []string{}}

	charlie.wantError(http.StatusConflict, "invalid_transition", "PUT", notebook+"/draft", edit)
	bob.wantError(http.StatusForbidden, "forbidden", "POST", notebook+"/revise", object{})
	charlie.want(http.StatusCreated, "POST", notebook+"/revise", object{})
	charlie.wantError(http.StatusConflict, "active_revision_exists", "POST", notebook+"/revise", object{})
	bob.wantError(http.StatusForbidden, "forbidden", "PUT", notebook+"/draft", edit)
	bob.want(http.StatusForbidden, "POST", notebook+"/submit", object{})
	s.as("diana").want(http.StatusNotFound, "PUT", notebook+"/draft", edit)
	s.as("alice").want(http.StatusOK, "PUT", notebook+"/draft", edit)
	charlie.submit(notebook)
	charlie.wantError(http.StatusConflict, "invalid_transition", "PUT", notebook+"/draft", edit)
}

func testAPIRollback(s *apiServer) {
	charlie := s.as("charlie")
	notebook := charlie.publish("team", 1)
	first := charlie.want(http.StatusOK, "GET", notebook, nil)["publishedRevision"].(object)["id"]
	charlie.want(http.StatusCreated, "POST", notebook+"/revise", object{})
	charlie.want(http.StatusOK, "PUT", notebook+"/draft", object{"title": "Second", "body": "second text", "tags": []string{}})
	s.as("bob").want(http.StatusNoContent, "POST", charlie.submit(notebook)+"/approve", object{})

	charlie.want(http.StatusCreated, "POST", notebook+"/revise", object{"sourceRevisionId": first})
	latest := charlie.want(http.StatusOK, "GET", notebook, nil)["latestRevision"].(object)
	if latest["body"] != "first text" || latest["status"] != "draft" {
		s.Fatalf("unexpected rollback draft: %v", latest)
	}
}

func testAPIDelete(s *apiServer) {
	charlie, bob, alice := s.as("charlie"), s.as("bob"), s.as("alice")
	draft := charlie.draft("private", 1)
	bob.want(http.StatusNotFound, "DELETE", draft, nil)
	charlie.want(http.StatusNoContent, "DELETE", draft, nil)
	charlie.want(http.StatusNotFound, "GET", draft, nil)

	live := charlie.publish("team", 1)
	bob.want(http.StatusForbidden, "DELETE", live, nil)
	if w := charlie.send("DELETE", live, ""); w.Code != http.StatusForbidden && w.Code != http.StatusConflict {
		s.Fatalf("owner deleted live work: %d", w.Code)
	}
	charlie.want(http.StatusCreated, "POST", live+"/revise", object{})
	charlie.want(http.StatusNoContent, "DELETE", live, nil)
	charlie.want(http.StatusOK, "GET", live, nil)
	alice.want(http.StatusNoContent, "DELETE", live, nil)
	charlie.want(http.StatusNotFound, "GET", live, nil)
}

func testAPIReviews(s *apiServer) {
	charlie, bob, rita := s.as("charlie"), s.as("bob"), s.as("rita")
	notebook := charlie.draft("team", 1)
	review := charlie.submit(notebook)

	charlie.wantError(http.StatusForbidden, "forbidden", "GET", "/approvals", nil)
	charlie.want(http.StatusForbidden, "POST", review+"/approve", object{})
	rita.want(http.StatusNotFound, "GET", review, nil)
	rita.want(http.StatusNotFound, "POST", review+"/approve", object{})
	rita.want(http.StatusNotFound, "POST", review+"/reject", object{"note": "no"})
	if queue := rita.want(http.StatusOK, "GET", "/approvals", nil)["revisions"].([]any); len(queue) != 0 {
		s.Fatalf("another team's work is in the queue: %v", queue)
	}
	if queue := bob.want(http.StatusOK, "GET", "/approvals", nil)["revisions"].([]any); len(queue) != 1 {
		s.Fatalf("got %d in the queue, want 1", len(queue))
	}
	if bob.want(http.StatusOK, "GET", review, nil)["canApprove"] != true {
		s.Fatal("the reviewer cannot approve")
	}
	bob.wantError(http.StatusUnprocessableEntity, "validation_failed", "POST", review+"/reject", object{"note": " "})
	bob.want(http.StatusNoContent, "POST", review+"/reject", object{"note": "add a rollback step"})
	bob.wantError(http.StatusConflict, "invalid_transition", "POST", review+"/approve", object{})

	charlie.want(http.StatusCreated, "POST", notebook+"/revise", object{})
	bob.want(http.StatusNoContent, "POST", charlie.submit(notebook)+"/approve", object{"note": "good"})
}

func testAPISelfReview(s *apiServer) {
	for _, name := range []string{"bob", "alice"} {
		author := s.as(name)
		review := author.submit(author.draft("team", 1))
		if author.want(http.StatusOK, "GET", review, nil)["canApprove"] != false {
			s.Errorf("%s is offered their own work", name)
		}
		author.wantError(http.StatusForbidden, "self_approval", "POST", review+"/approve", object{})
		author.wantError(http.StatusForbidden, "self_approval", "POST", review+"/reject", object{"note": "no"})
	}
}

func testAPIEditorReview(s *apiServer) {
	charlie, alice := s.as("charlie"), s.as("alice")
	notebook := charlie.draft("public", 0)
	alice.want(http.StatusOK, "PUT", notebook+"/draft", object{"title": "Mine", "body": "rewritten", "tags": []string{}})
	review := charlie.submit(notebook)
	if alice.want(http.StatusOK, "GET", review, nil)["canApprove"] != false {
		s.Error("the editor is offered their own work")
	}
	alice.wantError(http.StatusForbidden, "self_approval", "POST", review+"/approve", object{})
	s.as("bob").want(http.StatusNoContent, "POST", review+"/approve", object{})
}

func testAPIDraftSecrecy(s *apiServer) {
	charlie, rita := s.as("charlie"), s.as("rita")
	draft := charlie.draft("public", 0)
	review := fmt.Sprintf("/approvals/%v", charlie.want(http.StatusOK, "GET", draft, nil)["notebook"].(object)["latestRevisionId"])
	rita.want(http.StatusNotFound, "GET", review, nil)
	rita.want(http.StatusNotFound, "POST", review+"/approve", object{})

	charlie.want(http.StatusCreated, "POST", draft+"/flags", object{"reason": "needs a check"})
	if flags := rita.want(http.StatusOK, "GET", "/moderation/flags", nil)["flags"].([]any); len(flags) != 0 {
		s.Errorf("a flag gives away the draft: %v", flags)
	}

	charlie.want(http.StatusOK, "PUT", draft+"/draft", object{"title": "Never sent", "body": "", "tags": []string{}})
	charlie.want(http.StatusOK, "PUT", draft+"/draft", object{"title": "Sent", "body": "", "tags": []string{}})
	charlie.submit(draft)
	if events := fmt.Sprint(rita.want(http.StatusOK, "GET", "/dashboard", nil)["recentEvents"]); strings.Contains(events, "Never sent") {
		s.Errorf("an event gives away an earlier title: %v", events)
	}
}

func testAPITags(s *apiServer) {
	charlie, diana := s.as("charlie"), s.as("diana")
	notebook := charlie.publish("public", 0)
	charlie.want(http.StatusCreated, "POST", notebook+"/revise", object{})
	charlie.want(http.StatusOK, "PUT", notebook+"/draft", object{"title": "Restart guide", "body": "", "tags": []string{"upcoming"}})
	if diana.lists("?tag=upcoming", notebook) || !diana.lists("?tag=ops", notebook) {
		s.Error("the draft changed the live tags")
	}
	s.as("bob").want(http.StatusNoContent, "POST", charlie.submit(notebook)+"/approve", object{})
	if !diana.lists("?tag=upcoming", notebook) || diana.lists("?tag=ops", notebook) {
		s.Error("approval did not publish the tags")
	}
}

func testAPIFlags(s *apiServer) {
	charlie, diana, bob, rita := s.as("charlie"), s.as("diana"), s.as("bob"), s.as("rita")
	notebook := charlie.publish("team", 1)
	diana.want(http.StatusNotFound, "POST", notebook+"/flags", object{"reason": "looks wrong"})
	charlie.want(http.StatusUnprocessableEntity, "POST", notebook+"/flags", object{"reason": ""})
	flag := fmt.Sprintf("/moderation/flags/%v/resolve", charlie.want(http.StatusCreated, "POST", notebook+"/flags", object{"reason": "out of date"})["id"])

	flags := func(c *client, status string) int {
		s.Helper()
		return len(c.want(http.StatusOK, "GET", "/moderation/flags?status="+status, nil)["flags"].([]any))
	}
	if flags(bob, "open") != 1 || flags(rita, "open") != 0 {
		s.Fatal("the flag is in the wrong queue")
	}
	charlie.want(http.StatusForbidden, "GET", "/moderation/flags", nil)
	charlie.want(http.StatusForbidden, "POST", flag, object{})
	rita.want(http.StatusNotFound, "POST", flag, object{})
	bob.want(http.StatusNoContent, "POST", flag, object{"resolutionNote": "updated"})
	bob.want(http.StatusConflict, "POST", flag, object{})
	if flags(bob, "open") != 0 || flags(bob, "resolved") != 1 {
		s.Fatal("the flag was not resolved")
	}
	bob.want(http.StatusBadRequest, "GET", "/moderation/flags?status=other", nil)
}

func testAPITeams(s *apiServer) {
	for name, want := range map[string]int{"alice": 2, "charlie": 1} {
		if teams := s.as(name).want(http.StatusOK, "GET", "/teams", nil)["teams"].([]any); len(teams) != want {
			s.Errorf("%s sees %d teams, want %d", name, len(teams), want)
		}
	}
}

func testAPIAdmin(s *apiServer) {
	alice, bob := s.as("alice"), s.as("bob")
	member := object{"email": "New@Example.com", "password": testPassword, "teamId": 2, "role": "member"}
	bob.want(http.StatusForbidden, "GET", "/admin/teams", nil)
	bob.want(http.StatusForbidden, "GET", "/admin/audit", nil)
	bob.want(http.StatusForbidden, "POST", "/admin/teams", object{"name": "Sales"})
	bob.want(http.StatusForbidden, "POST", "/admin/members", member)

	alice.want(http.StatusCreated, "POST", "/admin/teams", object{"name": "Sales"})
	alice.wantError(http.StatusConflict, "duplicate_team", "POST", "/admin/teams", object{"name": "Sales"})
	alice.want(http.StatusCreated, "POST", "/admin/members", member)
	member["password"] = "a different one"
	alice.wantError(http.StatusConflict, "duplicate_email", "POST", "/admin/members", member)
	s.as("new") // the first password still works

	member["email"], member["teamId"] = "lost@example.com", 99
	alice.want(http.StatusNotFound, "POST", "/admin/members", member)
	member["teamId"], member["role"] = 1, "admin"
	alice.want(http.StatusUnprocessableEntity, "POST", "/admin/members", member)

	page := alice.want(http.StatusOK, "GET", "/admin/audit?event_type=member_onboarded&limit=1", nil)
	if events := page["events"].([]any); len(events) != 1 {
		s.Fatalf("got %d onboarding events, want 1", len(events))
	}
	alice.want(http.StatusBadRequest, "GET", "/admin/audit?limit=1000", nil)
}
