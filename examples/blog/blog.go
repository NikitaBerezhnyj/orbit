// Package blog is a small example app: users with roles, and posts that
// everyone can read but only their owner or an admin can change. Signed-in
// users can read the users collection, so `?expand=owner_id` shows a post's author,
// and each user can upload their own avatar.
package blog

import "github.com/NikitaBerezhnyj/orbit"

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

	app.Read("posts", func(*orbit.Ctx) orbit.Filter { return orbit.Allow() })
	app.Read("users", func(c *orbit.Ctx) orbit.Filter {
		if c.User == nil {
			return nil
		}
		return orbit.Allow()
	})
	app.Update("users", func(c *orbit.Ctx) orbit.Filter {
		if c.User == nil {
			return nil
		}
		return orbit.Eq("id", c.User.ID)
	})
	app.Create("posts", func(c *orbit.Ctx) bool { return c.User != nil })
	app.Update("posts", ownerOrAdmin)
	app.Delete("posts", ownerOrAdmin)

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
}
