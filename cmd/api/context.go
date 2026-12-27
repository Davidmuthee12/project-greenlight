package main

import (
	"context"
	"net/http"

	"github.com/Davidmuthee12/greenlight/internal/data"
)

// Define a custom contextKey type, with the underlying type string.
type contextKey string

// Convert the string "user" to a contextKey type and assign it to the userContextKey
// constant. Well use this constant as the key for getting and setting user information
// in the request context.
const userContextKey = contextKey("user")

// The contextSetUser() method returns a new copy of the request with the provided
// User struct added to the context.note that we use our userContextKey constant as the
// key.
func (app *application) contextSetUser(r *http.Request, user *data.User) *http.Request {
	ctx := context.WithValue(r.Context(), userContextKey,user)
	return r.WithContext(ctx)
}

// The contextSetUser() retrieves the User struct from the request context. The only
// time that well use this helper is when we logically expect there to be User struct
// value in the context, and if it doesnt exists it will firmly be an 'unexpected' error.
// As we discussed earlier in the book, its OK to panic in those circumstances.
func (app *application) contextGetUser(r *http.Request) *data.User {
	user, ok := r.Context().Value(userContextKey).(*data.User)
	if !ok {
		panic("missing user value in the request context")
	}

	return user
}

