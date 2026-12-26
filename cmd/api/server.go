package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func (app *application) serve() error {
	// declare a HTTP server with some sensible timeout settings,shich listens on the
	// port provided in the config struct and uses the servermux created above as the
	// handler
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", app.config.port),
		Handler:      app.routes(),
		IdleTimeout:  time.Minute,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	// Create a shutdownError channel. We use this to receive any errors returned
	// by the graceful Shutdown() function
	shutdownError := make(chan error)

	// start a background goroutine
	go func() {
		// Create a quit channel which carries os.Signal values.
		quit := make(chan os.Signal, 1)

		// Use signal.Notify() to listen for incoming SIGINT and SIGTERM signals and
		// relay them to the quit channel.Any other signals will not be caught by
		// signal.Notify() and will retain their default behaviour.
		signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

		// read the signal fro the quit channel. This code will block until a signal is 
		// received.
		s := <-quit

		// Log a message to say that the signal has been caught. NOtice that we also
		// call the String() method on the signal to get the signal name and include it 
		// in the log entry properties.
		app.logger.PrintInfo("caught signal", map[string]string{
			"signal": s.String(),
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// call shutdown() on our server, passing in the context we jusr made.
		// Shutdown() will return nil if the graceful shutdown was succesful, or an
		// error (which may happen because of a problem closing the listeners, or
		// because the shutdown didnt complete before the 5-second context deadline is 
		// hit). we relay this return value to the shutdownError channel.
		err := srv.Shutdown(ctx)
		if err != nil {
			shutdownError <- err
		}

		// Log a message to say that were waiting for any background goroutine to
		// complete their tasks.
		app.logger.PrintInfo("completing background tasks", map[string]string{
			"addr": srv.Addr,
		})

		// call wait() to block untill our Waitgroup counter is zero --- essentially
		// blocking until the backgorund goroutine have finished. Then we return nil on 
		// the shutdownError channel, to inidcate that the shutdown completes without
		// any issues.
		app.wg.Wait()
		shutdownError <- nil
		
	}()

	app.logger.PrintInfo("starting server", map[string]string{
		"addr": srv.Addr,
		"env":  app.config.env,
	})

	// calling Shutdown() on our server will cause ListenAndServe() to immediately
	// return a http.ErrServerClosed error. So if we see this error, it is actually a
	// good thing and an indication that the graceful shutdown has started. So we check
	// specifically for this, only returning the error if it is NOT http.ErrServerClosed.
	err := srv.ListenAndServe()
	if !errors.Is(err,http.ErrServerClosed) {
		return err
	}

	// otherwise, we wait to receive the return value from shutdown() on the 
	// return a http.ErrServerClosed error. So if we see this error, it is actually a 
	// good thing and an indication that the graceful shutdown has started. So we check
	// specifically for this, only retirning the error i it is NOT htp.ErrServerClosed.
	err = <-shutdownError
	if err != nil {
		return err
	}

	// At this point we know that the graceful shutdown completed succesful and we 
	// log a "stopped server" message.
	app.logger.PrintInfo("stopped server", map[string]string{
		"addr": srv.Addr,
	})

	return nil
}