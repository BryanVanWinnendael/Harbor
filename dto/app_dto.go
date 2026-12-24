package dto

type NewApp struct {
	Kind     string
	Name     string
	Password string
	Database string
	Port     string
	Public   bool
}
