package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/sso"
)

// Share short-lived counts across readers. Never retain upstream player lists.
type publicRoomCache struct {
	mu       sync.Mutex
	expires  time.Time
	snapshot *sso.ServerRooms
}

func (c *publicRoomCache) load(ctx context.Context) *sso.ServerRooms {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.snapshot
	}
	if ctx.Err() != nil {
		return nil
	}
	batch := startLobbyBatch(ctx, false)
	if batch == nil || len(batch.games) == 0 {
		return nil
	}
	batch.wg.Wait()
	if ctx.Err() != nil {
		return nil
	}
	result := &sso.ServerRooms{Total: len(batch.games), Checked: time.Now().Unix(), Games: []sso.OccupiedGame{}}
	for _, game := range batch.games {
		if !game.Available {
			continue
		}
		result.Responding++
		title := versePlain(game.Title, 70)
		if title == "" || strings.ContainsAny(title, "<>@") {
			continue
		}
		row := sso.OccupiedGame{Title: title}
		for _, room := range game.Rooms {
			n := len(room.Players)
			if room.Private || n < 1 || n > room.Capacity || room.Capacity > 65535 {
				continue
			}
			row.Seats = append(row.Seats, [2]int{n, room.Capacity})
		}
		if len(row.Seats) > 0 {
			sort.Slice(row.Seats, func(i, j int) bool {
				a, b := row.Seats[i], row.Seats[j]
				if (a[0] == a[1]) != (b[0] == b[1]) {
					return a[0] < a[1]
				}
				if a[0] != b[0] {
					return a[0] > b[0]
				}
				return a[1] < b[1]
			})
			result.Games = append(result.Games, row)
		}
	}
	sort.SliceStable(result.Games, func(i, j int) bool { return len(result.Games[i].Seats) > len(result.Games[j].Seats) })
	c.snapshot = result
	c.expires = time.Now().Add(10 * time.Second)
	return result
}

func describeServerRooms(data *sso.ServerRooms) string {
	if data == nil || data.Responding == 0 {
		return "Game servers unavailable. Try again shortly."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**Game servers** · %d/%d responding · <t:%d:R>\n", data.Responding, data.Total, data.Checked)
	if len(data.Games) == 0 {
		b.WriteString("No occupied public rooms reported by responding servers.")
	}
	for _, g := range data.Games {
		if b.Len() > 1500 {
			b.WriteString("More games available in the server menu.")
			break
		}
		used, capacity := 0, 0
		for _, seat := range g.Seats {
			used += seat[0]
			capacity += seat[1]
		}
		fmt.Fprintf(&b, "`%s` · %d rooms · %d/%d seats\n", g.Title, len(g.Seats), used, capacity)
	}
	return b.String()
}
