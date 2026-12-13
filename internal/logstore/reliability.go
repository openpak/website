package logstore

import (
	"context"
	"strings"
	"time"
)

// Only known Switch NEX services emit the transport messages classified below.
const nexGames = `animal-crossing-new-horizons arms astroneer castle-crashers-remastered
clubhouse-games-51 dont-starve-together duck-game full-metal-furies gang-beasts
heroes-of-hammerwatch kirbys-dream-buffet lethal-league-blaze luigis-mansion-3
mario-golf-super-rush mario-kart-8-deluxe mario-party-superstars mario-strikers-battle-league
mario-tennis-aces minecraft monopoly nidhogg-2 nobody-saves-the-world pac-man-99 pico-park
risk-of-rain risk-of-rain-2 risk-of-rain-returns rivals-of-aether speedrunners splatoon-2
streets-of-rage-4 super-mario-3d-world-bowsers-fury super-mario-bros-35 super-mario-maker-2
super-mario-odyssey super-smash-bros-ultimate tetris-99 tmnt-shredders-revenge`

const nplnGames = `bayonetta-3 core-keeper dinkum endless-ocean-luminous go-go-town hamster-playground
human-fall-flat metal-gear-solid-peace-walker monster-hunter-rise plateup pokemon-legends-arceus
pokemon-scarlet-violet splatoon-3 stardew super-mario-party-jamboree terraria wavecade wonder`

type Signal struct {
	Name                                           string
	Recent, Previous, RecentIssues, PreviousIssues int
}

const signalSQL = `
WITH events AS (
 SELECT ts >= now()-interval '24 hours' AS recent,
 CASE WHEN service='openpak-saves' THEN
 CASE WHEN msg LIKE '%/finish_upload status=%' THEN 'Upload'
 WHEN msg LIKE '%/finish_download status=%' THEN 'Download' END
 WHEN msg LIKE '%prudplite: CONNECT bad signature from %' THEN 'Invalid signature · '||substr(service,16)
 WHEN msg LIKE '%prudplite: CONNECT rejected from %' THEN 'Rejected connection · '||substr(service,16)
 WHEN msg LIKE '%[RPC=] /%/CreateUser code=Unimplemented ms=%' THEN 'CreateUser unavailable · '||substr(service,9)
 WHEN msg LIKE '%] matchmake: joined gid=%' OR msg LIKE '%] matchmake: auto-joined gid=%' THEN 'Join · '||substr(service,16)
 WHEN msg LIKE '% connected carriage=%reason: %' THEN 'Close · '||substr(service,16) END AS kind,
 CASE WHEN service='openpak-saves' THEN msg !~ ' status=2[0-9]{2}( |$)'
 ELSE msg LIKE '%reason: idle timeout:%' OR msg LIKE '%reason: read:%' END AS issue
 FROM log_lines WHERE ts>=now()-interval '48 hours' AND ts<now() AND service=ANY($1::text[])
 AND (service<>'openpak-saves' OR (msg LIKE '%save_data_archives/%' AND msg NOT LIKE '%component_files/%' AND msg ~ '/finish_(download|upload) status=[0-9]{3}( |$)'))
)
SELECT kind,count(*) FILTER(WHERE recent),count(*) FILTER(WHERE NOT recent),
count(*) FILTER(WHERE recent AND issue),count(*) FILTER(WHERE NOT recent AND issue)
FROM events WHERE kind IS NOT NULL GROUP BY kind ORDER BY kind`

func (s *Store) Reliability(ctx context.Context) ([]Signal, error) {
	s.signalMu.Lock()
	defer s.signalMu.Unlock()
	if time.Now().Before(s.expires) {
		return s.signals, nil
	}
	names := []string{"openpak-saves"}
	for _, game := range strings.Fields(nplnGames) {
		names = append(names, "openpak-"+game)
	}
	for _, game := range strings.Fields(nexGames) {
		names = append(names, "openpak-switch-"+game)
	}
	rows, err := s.pool.Query(ctx, signalSQL, names)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Signal
	for rows.Next() {
		var x Signal
		if err := rows.Scan(&x.Name, &x.Recent, &x.Previous, &x.RecentIssues, &x.PreviousIssues); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.signals = out
	s.expires = time.Now().Add(5 * time.Minute)
	return out, nil
}
