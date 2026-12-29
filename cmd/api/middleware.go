package main

import (
	"errors"
	"expvar"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Davidmuthee12/greenlight/internal/data"
	"github.com/Davidmuthee12/greenlight/internal/validator"
	"github.com/felixge/httpsnoop"
	"golang.org/x/time/rate"
)

func (app *application) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// we create a deferred function (which wil always be run in the event of a panic
		// as GO unwinds the stack).
		defer func() {
			// use the builtin recover function to check if there has been a panic or 
			// not.
			if err := recover(); err != nil {
				w.Header().Set("Connection", "close")
				app.serverErrorResponse(w, r, fmt.Errorf("%s", err))
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func (app *application) rateLimit(next http.Handler) http.Handler {
	// Define a client struct tohold the rate limiter and last seen time for each
	// client.
	type client struct {
		limiter *rate.Limiter
		lastSeen time.Time
	}


	// Declare a mutex and a map to hold the clients IP addresses and rate limiters.
	var (
		mu		sync.Mutex
		clients = make(map[string]*client)
	)

	// Launch a background goroutine which removes old entries from the clients map once 
	// every minute.
	go func() {
		for {
			time.Sleep(time.Minute)

			// Lock the mutex toprevent any rate limiter checks from happening while
			// the cleanup is taking place
			mu.Lock()

			// Loop thorugh all clients. If they havent been seen within the last three
			// minutes, delete the corresponding entry from the map.
			for ip, client := range clients {
				if time.Since(client.lastSeen) > 3*time.Minute {
					delete(clients,ip)
				}
			}
			// Importantly, unlock the mutex when the cleanup is complete.
			mu.Unlock()
		}
	}()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Extract the clients IP address from the request.
		if app.config.limiter.enabled {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				app.serverErrorResponse(w, r, err)
				return 
			}

			// Lock the mutex to prevent this code from being executed concurrently,
			mu.Lock()

			// Check to see if the IP address already exists in the map. If it doesnt, then
			// initiaize a new rate limiter and add the IP address and limiter to the map.
			if _, found := clients[ip]; !found {
				clients[ip] = &client{
					limiter: rate.NewLimiter(rate.Limit(app.config.limiter.rps), app.config.limiter.burst),
				}
			}

			// update the last seen time for the client
			clients[ip].lastSeen = time.Now()


			// call limiter.Allow() to see if the request is permitted, and if its not,
			// then we call the rateLimitExceededResponse() helper to return a 429 Too Many
			// Request response (we will create this helper in a minute).
			if !clients[ip].limiter.Allow() {
				mu.Unlock()
				app.rateLimitExceededResponse(w, r)
				return 
			}

			mu.Unlock()
		}
		next.ServeHTTP(w,r)
	})
}

func (app *application) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Add the "Vary: Authorization" header to the response. This indicates to any
		// caches that the response may vary based on the value of the Authorization
		// header in the request
		w.Header().Add("Vary", "Authorization")

		// Retrieve the value of the Authorization header from the request.This will 
		// return the empty string "" if ther is no such header found.
		authorizationHeader := r.Header.Get("Authorization")

		// if there is no Authorization header found, use the contextSetUser() helper 
		// that we just made to add the AnonymousUser to the request context. Then we 
		// call the next handler in the chain and return without executing any of the 
		// code below.
		if authorizationHeader == "" {
			r = app.contextSetUser(r, data.AnonymousUser)
			next.ServeHTTP(w, r)
			return 
		}

		// Otherwise, we expect the value of the Authorization header to be in the format
		// "Bearer <token>". We try to split this into its constituent parts,and if the 
		// header isnt in the expected format we return a 401 Unauthorized response
		// using the invalidAuthenticationTokenResponse() helper .
		headerParts := strings.Split(authorizationHeader, " ")
		if len(headerParts) != 2 || headerParts[0] != "Bearer" {
			app.invalidAuthenticationTokenResponse(w, r)
			return 
		}

		// Extract the actual authentication token from the header parts.
		token := headerParts[1]

		// Validate the token to make sure it is in a sensible format.
		v := validator.New()

		if data.ValidateTokenPlaintext(v, token); !v.Valid() {
			app.invalidAuthenticationTokenResponse(w, r)
			return 
		}

		user, err := app.models.Users.GetForToken(data.ScopeAuthentication, token)
		if err != nil {
			switch {
			case errors.Is(err, data.ErrRecordNotFound):
				app.invalidAuthenticationTokenResponse(w, r)
			default:
				app.serverErrorResponse(w, r, err)
			}
			return 
		}

		r = app.contextSetUser(r, user)

		// call the next handler in the chain
		next.ServeHTTP(w, r)
	})
}

func (app *application) requireAuthenticatedUser(next http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := app.contextGetUser(r)

		if user.IsAnonymous() {
			app.authenticationRequiredResponse(w, r)
			return 
		}

		next.ServeHTTP(w, r)
	})
}

func (app *application) requireActivatedUser(next http.HandlerFunc) http.HandlerFunc {
	fn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Use the contextGetUser() to retrieve the user 
		// information from the request context.
		user := app.contextGetUser(r)

		if !user.Activated {
			app.inactiveAccountResponse(w, r)
			return 
		}

		next.ServeHTTP(w, r)
	})

	return app.requireAuthenticatedUser(fn)
}

func (app *application) requirePermission(code string, next http.HandlerFunc) http.HandlerFunc {
	fn := func(w http.ResponseWriter, r *http.Request) {
		user := app.contextGetUser(r)

		// get the slice of permission for the user.
		permissions, err  := app.models.Permissions.GetAllforUser(user.ID)
		if err != nil {
			app.serverErrorResponse(w, r, err)
			return 
		}

		// check if the slice includes the required permission. if it doesnt, then
		// return a 403 forbidden response.
		if !permissions.Include(code) {
			app.notPermittedResponse(w, r)
			return 
		}

		next.ServeHTTP(w, r)
	}

	return app.requireActivatedUser(fn)
}

func (app *application) enableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")

		w.Header().Add("Vary", "Access-Control-Request-Method")

		origin := r.Header.Get("origin")

		if origin != "" && len(app.config.cors.trustedOrigins) != 0 {
			for i := range app.config.cors.trustedOrigins {
				if origin == app.config.cors.trustedOrigins[i] {
					w.Header().Set("Access-Control-Allow-Origin", origin)

					if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
						// set the necessary preflight response headers
						w.Header().Set("Access-Control-Allow-Methods", "OPTIONS, PUT, PATCH, DELETE")
						w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")

						// write the headers along with a 200 OK status and return from 
						// the middleware with no further action
						w.WriteHeader(http.StatusOK)
						return
					}
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (app *application) metrics(next http.Handler) http.Handler {
	// initialize the new expvar variables when the middleware chain is first built.
	totalRequestRecieved := expvar.NewInt("total_request_received")
	totalResponsesSent := expvar.NewInt("total_responses_sent")
	totalProcessingTimeMicroseconds := expvar.NewInt("total_processing_time_us")

	totalResponseSentByStatus := expvar.NewMap("total_response_sent_by_status")

	// the following code will be run for every request...
	return  http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// increment the request received count, like before
		totalRequestRecieved.Add(1)

		// call the httpsnoop.CaptureMetrics() function, passing in the next handler in
		// the chain along with the existing http.ResponseWriter and http.Request. This 
		// returns the metrics struct that we saw above.
		metrics := httpsnoop.CaptureMetrics(next, w, r)

		totalResponsesSent.Add(1)

		// Get the request processing time in microseconds from httpsnoop and increment
		// the cumulative processing time.
		totalProcessingTimeMicroseconds.Add(metrics.Duration.Microseconds())

		// Use the Add() method to increment the count for the given status code by 1.
		// Note that the expvar map is string-keyed, so we need to use the strconv.Itoa()
		// function to convert the status code (which is an integer) to a string.
		totalResponseSentByStatus.Add(strconv.Itoa(metrics.Code), 1)
	})
}