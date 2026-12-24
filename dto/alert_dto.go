package dto

type AlertSettings struct {
	Enabled   bool
	Recipient string
	Host      string
	Port      string
	Username  string
	Password  string
}
