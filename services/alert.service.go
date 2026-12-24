package services

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/BryanVanWinnendael/Harbor/db"
	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
)

// One email per container in this time, so a container that keeps crashing doesn't fill the inbox
const alertPause = 15 * time.Minute

func NewAlertServices(cli *client.Client, store db.Store) *AlertServices {
	return &AlertServices{cli: cli, store: store}
}

type AlertServices struct {
	cli   *client.Client
	store db.Store
}

func (as *AlertServices) GetSettings() (s dto.AlertSettings, err error) {
	err = as.store.Db.QueryRow(`SELECT enabled, spikes, recipient, host, port, username, password FROM alert_settings`).
		Scan(&s.Enabled, &s.Spikes, &s.Recipient, &s.Host, &s.Port, &s.Username, &s.Password)
	return s, err
}

func (as *AlertServices) SaveSettings(s dto.AlertSettings) error {
	if s.Enabled {
		if _, err := mail.ParseAddress(s.Recipient); err != nil {
			return errors.New("enter a valid email address")
		}
		if s.Host == "" || s.Port == "" {
			return errors.New("enter the mail server and its port")
		}
	}

	old, err := as.GetSettings()
	if err != nil {
		return err
	}
	// The form never shows the saved password. It is only kept for the server it was meant for
	if s.Password == "" && s.Host == old.Host && s.Username == old.Username {
		s.Password = old.Password
	}

	_, err = as.store.Db.Exec(`UPDATE alert_settings SET enabled = ?, spikes = ?, recipient = ?, host = ?, port = ?, username = ?, password = ?`,
		s.Enabled, s.Spikes, s.Recipient, s.Host, s.Port, s.Username, s.Password)
	return err
}

func (as *AlertServices) SendTest() error {
	s, err := as.GetSettings()
	if err != nil {
		return err
	}
	return sendMail(s, "Harbor test email", "Email alerts work. Harbor will write to this address when a container needs attention.")
}

// Watch emails about containers that need attention, for as long as Harbor runs.
func (as *AlertServices) Watch() {
	filter := filters.NewArgs(filters.Arg("type", "container"))
	for _, event := range []string{"kill", "die", "oom", "health_status"} {
		filter.Add("event", event)
	}

	w := alertWatcher{killed: map[string]time.Time{}, alerted: map[string]time.Time{}}
	for {
		messages, errs := as.cli.Events(context.Background(), events.ListOptions{Filters: filter})
		for connected := true; connected; {
			select {
			case event := <-messages:
				s, err := as.GetSettings()
				if err != nil || !s.Enabled {
					continue
				}
				if problem := w.problem(event, time.Now()); problem != "" {
					go func() {
						name := event.Actor.Attributes["name"]
						body := fmt.Sprintf("%s %s.\n\nImage: %s\nTime: %s", name, problem, event.Actor.Attributes["image"], time.Unix(event.Time, 0).Format(time.RFC1123))
						if err := sendMail(s, name+" "+problem, body); err != nil {
							log.Println("Couldn't send the alert email:", err)
						}
					}()
				}
			case <-errs:
				connected = false
			}
		}
		time.Sleep(5 * time.Second) // Docker is restarting
	}
}

type alertWatcher struct {
	killed  map[string]time.Time // when someone last stopped or killed a container
	alerted map[string]time.Time
}

// problem describes what is wrong, or is empty when nobody has to know.
func (w alertWatcher) problem(event events.Message, now time.Time) (problem string) {
	id, exitCode := event.Actor.ID, event.Actor.Attributes["exitCode"]

	switch event.Action {
	case events.ActionKill:
		w.killed[id] = now
	case events.ActionDie:
		// A stop on purpose is a kill first
		onPurpose := now.Sub(w.killed[id]) < 5*time.Minute
		delete(w.killed, id)
		if !onPurpose && exitCode != "0" {
			problem = "stopped unexpectedly with exit code " + exitCode
		}
	case events.ActionOOM:
		problem = "ran out of memory"
	case events.ActionHealthStatusUnhealthy:
		problem = "is unhealthy"
	}

	if problem == "" || now.Sub(w.alerted[id]) < alertPause {
		return ""
	}
	w.alerted[id] = now
	return problem
}

func sendMail(s dto.AlertSettings, subject, body string) error {
	address, dialer := net.JoinHostPort(s.Host, s.Port), &net.Dialer{Timeout: 15 * time.Second}
	tlsConfig := &tls.Config{ServerName: s.Host}

	var conn net.Conn
	var err error
	if s.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, tlsConfig)
	} else {
		conn, err = dialer.Dial("tcp", address)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))

	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if s.Username != "" {
		// Refuses to send the password over a connection that isn't encrypted
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return err
		}
	}

	to, err := mail.ParseAddress(s.Recipient)
	if err != nil {
		return err
	}
	from := to
	if sender, err := mail.ParseAddress(s.Username); err == nil {
		from = sender
	}
	from.Name = "Harbor"

	if err := c.Mail(from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	message := []string{
		"From: " + from.String(),
		"To: <" + to.Address + ">",
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"Content-Type: text/plain; charset=utf-8",
		"",
		strings.ReplaceAll(body, "\n", "\r\n"),
	}
	if _, err := w.Write([]byte(strings.Join(message, "\r\n"))); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
