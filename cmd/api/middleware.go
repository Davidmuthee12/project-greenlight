package main

import (
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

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