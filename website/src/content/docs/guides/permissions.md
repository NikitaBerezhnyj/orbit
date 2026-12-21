---
title: Roles and permissions
description: Let roles grant named permissions that rules check.
sidebar:
  order: 12
---

A role can grant named permissions. Rules, hooks and custom routes ask whether the user holds one, so the check does not repeat role names.

```go
const (
	Admin  = orbit.Role("admin")
	Editor = orbit.Role("editor")
	Reader = orbit.Role("reader")

	Publish = orbit.Permission("posts.publish")
	Pin     = orbit.Permission("posts.pin")
)

app.Roles(Admin, Editor, Reader)
app.DefaultRole(Reader)
app.Permissions(Publish, Pin)

app.Grant(Admin, Publish, Pin)
app.Grant(Editor, Publish)
```

Use the permission in a rule or a hook:

```go
app.CreateRule("posts", func(c *orbit.Ctx) bool { return c.User.Can(Publish) })

app.BeforeCreate("posts", func(c *orbit.Ctx, _ *orbit.Record) error {
	if !c.User.Can(Pin) {
		return errors.New("cannot pin")
	}
	return nil
})
```

`Can` is safe on an anonymous request: `c.User` is nil and `Can` returns false.

## Rules

- Permissions and grants live in code only. There is no table and no migration.
- Granting a permission that was not declared with `app.Permissions`, or granting to a role that was not declared with `app.Roles`, stops startup with an error.
- Grants belong to the App, so two Apps in one process do not share them. Call `app.Grant` at startup.
