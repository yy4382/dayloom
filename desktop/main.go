package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
	"github.com/yy4382/dayloom/pkg/client"
	"github.com/yy4382/dayloom/pkg/protocol"
)

type appState struct {
	mu        sync.Mutex
	win       *mygo.Window
	serverURL string
	token     string
	draft     string
	status    string
	cards     []protocol.JournalCard
}

func newAppState() *appState {
	cfg := loadConfig()
	return &appState{
		serverURL: cfg.ServerURL,
		token:     cfg.Token,
	}
}

func (a *appState) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *appState) refresh() {
	a.mu.Lock()
	url, tok := a.serverURL, a.token
	a.status = "Loading..."
	a.mu.Unlock()
	a.invalidate()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cards, err := client.New(url, tok).ListJournalCards(ctx, "", 100)
		a.mu.Lock()
		if err != nil {
			a.status = "Error: " + err.Error()
		} else {
			a.cards = cards
			a.status = fmt.Sprintf("%d entries", len(cards))
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

func (a *appState) addCard() {
	a.mu.Lock()
	url, tok := a.serverURL, a.token
	content := strings.TrimSpace(a.draft)
	if content == "" {
		a.mu.Unlock()
		return
	}
	a.draft = ""
	a.status = "Saving..."
	a.mu.Unlock()
	a.invalidate()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := client.New(url, tok).CreateJournalCard(ctx, protocol.CreateJournalCardRequest{
			RawContent: content,
		}, "")
		if err != nil {
			a.mu.Lock()
			a.status = "Error: " + err.Error()
			a.draft = content
			a.mu.Unlock()
			a.invalidate()
			return
		}
		a.refresh()
	}()
}

func (a *appState) deleteCard(id string) {
	a.mu.Lock()
	url, tok := a.serverURL, a.token
	a.status = "Deleting..."
	a.mu.Unlock()
	a.invalidate()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.New(url, tok).DeleteJournalCard(ctx, id); err != nil {
			a.mu.Lock()
			a.status = "Error: " + err.Error()
			a.mu.Unlock()
			a.invalidate()
			return
		}
		a.refresh()
	}()
}

func (a *appState) view(c *ui.Context) {
	a.mu.Lock()
	serverURL := a.serverURL
	token := a.token
	draft := a.draft
	status := a.status
	cards := append([]protocol.JournalCard(nil), a.cards...)
	a.mu.Unlock()

	saveRequested := false
	addRequested := false
	refreshRequested := false
	deleteID := ""

	ui.Column(c).Fill().Padding(12).Gap(8).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.TextInput(c, &serverURL).Grow(1)
			ui.TextInput(c, &token).Grow(1)
			if ui.Button(c, "Save").Clicked() {
				saveRequested = true
			}
			if ui.Button(c, "Refresh").Clicked() {
				refreshRequested = true
			}
			if ui.Button(c, "Updates").Clicked() {
				updater.CheckForUpdates()
			}
		})

		ui.Row(c).Gap(6).Children(func() {
			inp := ui.TextInput(c, &draft).Grow(1)
			if inp.Submitted() {
				addRequested = true
			}
			if ui.Button(c, "Add").Clicked() {
				addRequested = true
			}
		})

		if status != "" {
			ui.Text(c, status)
		}

		ui.Divider(c)

		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(6).Children(func() {
				for _, card := range cards {
					ui.Row(c).Key(card.ID).Gap(8).Children(func() {
						label := fmt.Sprintf("[%s %s] %s", card.LogicalDate, card.OccurredAt.Local().Format("15:04"), card.RawContent)
						ui.Text(c, label).Grow(1)
						if ui.Button(c, "Delete").Clicked() {
							deleteID = card.ID
						}
					})
				}
			})
		})
	})

	a.mu.Lock()
	a.serverURL = serverURL
	a.token = token
	a.draft = draft
	a.mu.Unlock()

	if saveRequested {
		_ = saveConfig(desktopConfig{ServerURL: serverURL, Token: token})
		a.refresh()
	} else if refreshRequested {
		a.refresh()
	} else if addRequested {
		a.addCard()
	} else if deleteID != "" {
		a.deleteCard(deleteID)
	}
}

func main() {
	mygo.Use(updater.Plugin)
	state := newAppState()

	mygo.App.WhenReady(func() {
		state.win = mygo.NewWindow(mygo.WindowOptions{
			Title:    "DayLoom",
			Width:    760,
			Height:   560,
			StateKey: "main",
			Content:  ui.View(state.view),
		})
		if state.token != "" {
			state.refresh()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
