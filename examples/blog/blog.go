// Package blog is a small example app: users with roles, and posts that
// everyone can read but only their owner or an admin can change. Signed-in
// users can read the users collection, so `?expand=owner_id` shows a post's author,
// and each user can upload their own avatar.
package blog

import (
	_ "embed"
	"encoding/csv"
	"io"
	"net/http"
	"os"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/plugins/oauth"
)

//go:embed oauth.html
var oauthPage []byte

const (
	Admin = orbit.Role("admin")
	User  = orbit.Role("user")
)

// Post is the typed view of the posts collection.
type Post struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	OwnerID string `json:"owner_id"`
}

// Setup declares the blog on app.
func Setup(app *orbit.App) {
	app.Roles(Admin, User)
	enableGitHubLogin(app)
	app.DefaultRole(User)

	app.UserFields(orbit.Fields{
		"avatar": orbit.File().MaxSize(1 << 20).Types("image/png", "image/jpeg"),
	})

	app.Collection("posts", orbit.Fields{
		"title":    orbit.String().Required(),
		"body":     orbit.String(),
		"owner_id": orbit.Relation("users").Required().OnDelete(orbit.Cascade),
	})

	ownerOrAdmin := func(c *orbit.Ctx) orbit.Filter {
		switch {
		case c.User == nil:
			return nil
		case c.User.Role == Admin:
			return orbit.Allow()
		}
		return orbit.Eq("owner_id", c.User.ID)
	}

	app.ReadRule("posts", func(*orbit.Ctx) orbit.Filter { return orbit.Allow() })
	app.ReadRule("users", func(c *orbit.Ctx) orbit.Filter {
		if c.User == nil {
			return nil
		}
		return orbit.Allow()
	})
	app.UpdateRule("users", func(c *orbit.Ctx) orbit.Filter {
		if c.User == nil {
			return nil
		}
		return orbit.Eq("id", c.User.ID)
	})
	app.CreateRule("posts", func(c *orbit.Ctx) bool { return c.User != nil })
	app.UpdateRule("posts", ownerOrAdmin)
	app.DeleteRule("posts", ownerOrAdmin)

	posts := orbit.Typed[Post](app, "posts")
	posts.BeforeCreate(func(c *orbit.Ctx, p *Post) error {
		p.OwnerID = c.User.ID
		return nil
	})

	type myPostsIn struct {
		Limit int `query:"limit"`
	}
	orbit.Route(app, "GET /api/my/posts", func(c *orbit.Ctx, in myPostsIn) ([]Post, error) {
		return posts.List(c, orbit.Query{Filter: orbit.Eq("owner_id", c.User.ID), Limit: in.Limit})
	}, orbit.Summary("Posts of the signed-in user"), orbit.RequireAuth())

	orbit.Route(app, "GET /api/posts/export", func(c *orbit.Ctx, _ struct{}) (orbit.Download, error) {
		list, err := posts.List(c, orbit.Query{Sort: []string{"title"}})
		if err != nil {
			return orbit.Download{}, err
		}
		pr, pw := io.Pipe()
		go func() {
			w := csv.NewWriter(pw)
			w.Write([]string{"id", "title", "body", "owner_id"})
			for _, p := range list {
				w.Write([]string{p.ID, p.Title, p.Body, p.OwnerID})
			}
			w.Flush()
			pw.CloseWithError(w.Error())
		}()
		return orbit.Download{Name: "posts.csv", ContentType: "text/csv", Reader: pr}, nil
	}, orbit.Summary("All posts as CSV"), orbit.RequireAuth())

	type importIn struct {
		File orbit.Upload `form:"file"`
	}
	type importOut struct {
		Created int `json:"created"`
	}
	orbit.Route(app, "POST /api/posts/import", func(c *orbit.Ctx, in importIn) (importOut, error) {
		f, err := in.File.Open()
		if err != nil {
			return importOut{}, orbit.ValidationError{"file": "required"}
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil || len(rows) == 0 {
			return importOut{}, orbit.ValidationError{"file": "not a CSV file"}
		}
		n := 0
		for _, row := range rows[1:] {
			if len(row) < 3 {
				continue
			}
			if err := posts.Create(c, &Post{Title: row[1], Body: row[2], OwnerID: c.User.ID}); err != nil {
				return importOut{}, err
			}
			n++
		}
		return importOut{Created: n}, nil
	}, orbit.Summary("Create posts from a CSV file (id,title,body columns)"), orbit.RequireAuth())
}

// enableGitHubLogin adds GitHub login and the page at /oauth when GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET are set.
func enableGitHubLogin(app *orbit.App) {
	id, secret := os.Getenv("GITHUB_CLIENT_ID"), os.Getenv("GITHUB_CLIENT_SECRET")
	if id == "" || secret == "" {
		return
	}
	app.Use(oauth.New(oauth.Config{
		RedirectURLs: []string{app.URL() + "/oauth"},
		Providers:    []oauth.Provider{oauth.GitHub(oauth.Credentials{ClientID: id, ClientSecret: secret})},
	}))
	app.HandleFunc("GET /oauth", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(oauthPage)
	})
}
