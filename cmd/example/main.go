// Command example runs an acceptor or initiator from a QuickFIX-style config:
//
//	go run ./cmd/example -config session.cfg
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"

	"github.com/JVEngine/quickfixg/quickfix"
)

type app struct{}

func (app) OnCreate(id quickfix.SessionID)                             { log.Println("created", id) }
func (app) OnLogon(id quickfix.SessionID)                              { log.Println("logon", id) }
func (app) OnLogout(id quickfix.SessionID)                             { log.Println("logout", id) }
func (app) ToAdmin(m *quickfix.Message, id quickfix.SessionID)         {}
func (app) FromAdmin(m *quickfix.Message, id quickfix.SessionID) error { return nil }
func (app) ToApp(m *quickfix.Message, id quickfix.SessionID) error     { return nil }
func (app) FromApp(m *quickfix.Message, id quickfix.SessionID) error {
	log.Println("app message", m)
	return nil
}

func main() {
	path := flag.String("config", "session.cfg", "settings file")
	flag.Parse()
	f, err := os.Open(*path)
	if err != nil {
		log.Fatal(err)
	}
	settings, err := quickfix.ParseSettings(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	var stop func()
	if a, err := quickfix.NewAcceptor(app{}, settings); err == nil {
		a.Start()
		stop = a.Stop
	} else if i, err2 := quickfix.NewInitiator(app{}, settings); err2 == nil {
		i.Start()
		stop = i.Stop
	} else {
		log.Fatal(err, err2)
	}
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
	stop()
}
