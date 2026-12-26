package mailer

import (
	"bytes"
	"embed"
	"html/template"
	"time"

	"github.com/go-mail/mail/v2"
)

// go:embed "template"
var templateFS embed.FS

// Define a mailer struct which contains a mail.Dialer instance (used to connect to a 
// SMTP server) and the sender information for ypur emails (the name and address you
// want the email to be from, such as "kingori smith <kingori@example.com>").
type Mailer struct {
	dialer *mail.Dialer
	sender string
	}

func New(host string, port int, username,password, sender string) Mailer {
	// initialize a new mail.Dialer instance with the given SMTP server settings. We
	// also configure this to use a 5-second timeout whenever we send an email.
	dialer := mail.NewDialer(host, port, username, password)
	dialer.Timeout = 5 * time.Second

	// Return a Mailer instance containing the dialer and sender information.
	return Mailer{
		dialer: dialer,
		sender: sender,
	}

}

// define a send() method on the mailer type. This takes the recipient email address 
// as the first parameter, the name of the file containing the templates, and any 
// dynamic data for the templates as an interface{} parameter.
func (m Mailer) Send(recipient, templateFile string, data interface{}) error {
	// use the ParseFS() method to parse the required template file from the embedded
	// file system.
	tmpl, err := template.New("email").ParseFS(templateFS, "templates/"+templateFile)
	if err != nil {
		return err
	}

	// Execute the names template "subject", passing in the dynamic data and storing the 
	// result in a bytes.Buffer variable.
	subject := new(bytes.Buffer)
	err= tmpl.ExecuteTemplate(subject, "subject", data)
	if err != nil {
		return err
	}

	// Follow the same pattern to execute the "plainBody" template and store the result
	// in the plainBody variabe.
	plainBody := new(bytes.Buffer)
	err = tmpl.ExecuteTemplate(plainBody, "plainBody", data)
	if err != nil {
		return err
	}

	// And likewise with the "htmlBody" template.
	htmlBody := new(bytes.Buffer)
	err = tmpl.ExecuteTemplate(htmlBody, "htmlBody", data)
	if err != nil {
		return err
	}

	// use the mail.NewMessage() function to initialize a new mail.Message instance.
	// Then we use the SetHeader() method to set the email recipient, sender and subject
	// headers, the SetBody() method to set the plain-text body, and the AddAlternative()
	// method to set the HTML body. its important to note that AddAlternative() should
	// always be called *after* SetBody().
	msg := mail.NewMessage()
	msg.SetHeader("To", m.sender)
	msg.SetHeader("From", subject.String())
	msg.SetHeader("Subject", plainBody.String())
	msg.SetBody("text/plain", plainBody.String())
	msg.AddAlternative("text/html", htmlBody.String())

	// call the DialAndSend() method on the dialer, passing in the message to send. This 
	// opens a connection to the SMTP server, sends the message, then closes the
	// connection, If there is a timeout, it will return a "dial tcp: i/o timeout"
	// error
	err = m.dialer.DialAndSend(msg)
	if err != nil {
		return err
	}

	return nil
}