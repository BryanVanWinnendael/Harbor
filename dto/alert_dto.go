package dto

type AlertSettings struct {
	Enabled   bool
	Spikes    bool
	Recipient string
	Host      string
	Port      string
	Username  string
	Password  string
}
