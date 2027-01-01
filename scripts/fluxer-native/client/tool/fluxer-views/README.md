# OpenPak views for Fluxer

The official #lobbies channel opens a session dashboard. POST /users/@me/openpak/lobbies
refreshes every 15 seconds while visible. Hiding the document cancels the request
and clears all room data. Showing it refreshes immediately with the same search
and filters. Public only excludes restricted sessions even when friends are present.
Private sessions remain marked private,
including those with visible friends. Switching accounts discards the entire view.

Games cards show `0 playing` when no count is reported for a title.
A failed status request still offers a retry.

The React desktop and web integration is based on the Fluxer submodule
at a53b8328. Work in a disposable export to keep the submodule clean.
From the Community root, set a scratch directory with ample free space.

```sh
export_dir=$(mktemp -d "$TMPDIR/fluxer-build.XXXXXXXX")
git -C fluxer archive HEAD | tar -xf - -C "$export_dir"
tool/fluxer-views/apply.sh "$export_dir"
```

The installer checks the upstream patch before changing files. Run the
upstream dependency install and build in the export. On upstream updates
review the discovery, account restore, private channel and forum call sites.
Keep OpenPak builds isolated from upstream desktop profiles and updates.

The OpenPak client accepts only the Community origin and its API path as
discovery inputs. The shared discovery parser checks advertised services
before the desktop client can cache a connection. The renderer rechecks
saved settings, including invite, gift, marketing and admin destinations.
External help links and links in messages are separate from server selection.

Run `node tool/fluxer-views/check-creation.cjs source` with NODE_PATH set
to the absolute path of `source/fluxer_app/node_modules`. Pass a saved
public discovery JSON file as a second argument to also check the full
runtime configuration. The check rejects other servers before sending
a discovery request and creates no live channels.

The stock client remains independent.
Only the OpenPak guild offers the extra choices when forums are enabled.
The picker values are local. Creation submits a standard forum with a
first-line topic marker, preserving parent and access settings. Keep the
marker when editing guidelines. The existing Calendar, Games and Help videos channels use their IDs.
Help videos keeps the original media channel and its discussion list.
New Help videos channels use forums with the same access checks.
Each view reads the same public OpenPak feeds across channels of its kind.
Access to a private discussion does not make the public feeds private.

To add a view, register a unique picker value, stable marker, icon, component
and name in boards.ts. Preserve earlier markers. The wrapper keeps the
Fluxer header and can return to the original thread list. The Games grid
reserves a square cover and two title lines. Details open in a dialog.

The Games dialog maps catalogue IDs 10 (Switch) and 1014 (Wii U) to
OpenMaker's smm2 and smm1 browse filters. Search text stays local until
the player opens the link. Only the Wii U dialog offers browse-only history.
The card grid does not contain search controls.

## Grid regression check

In a scratch directory with React, react-dom, esbuild and playwright-core
installed, copy Views.tsx, Views.module.css, guides.ts and check-cards.cjs there and run
`node check-cards.cjs`. Set CHROMIUM if Chromium is outside /usr/bin.
The test supplies synthetic games, intercepts every request and compares
all card dimensions before, during and after opening a dialog at five widths.

## Help videos

Run `python3 -B guides.py /path/to/pakka/internal/helpforum/catalog_data.json`
to refresh the ten complete language sets shared with Android. Commit
the generated guides.ts. Verify the localized MP4 links under
`https://openpak.org/media/guides/videos/{language}/{slug}.mp4` before
release. The browser test checks locale matching, all language choices,
title search, a narrow viewport and returning to Discussions.

## Build identity

The installer also runs `brand.py` with Python 3. It uses the Community
artwork in this repository and checks upstream strings before replacing
them. Build stable Linux packages with `FLUXER_OFFLINE=1`,
`BUILD_CHANNEL=stable` and `FLUXER_LAUNCH_COMMAND=openpak-community`.
This keeps the distro profile separate from stock Fluxer and disables upstream updates.
Keep the Linux install directory name `openpak-community` free of spaces
so Chromium can resolve its sandbox path. The menu label remains
`OpenPak Community`.
Verify the browser title, install manifest, launcher,
tray icon and OpenPak account handoff before distributing a new build.

Run `node check-creation.cjs "$export_dir"` with esbuild available after
installing dependencies in the export. This checks all picker choices,
the existing forum fallback, access overrides and instance restrictions.
It intercepts the channel command before it reaches the network.

## Browser sign-in on Linux

The branded client keeps its own protocol for app links. For sign-in,
use the built-in browser code handoff without a return URI. The server
rejects `org.openpak.community://handoff` with HTTP 400. A clean profile
alone misses this because Electron only offers the URI after registration.
Test with the packaged app registered as the default handler. Confirm the
browser opens the OpenPak account page and compare the code before approval.

## Hosted Community compatibility

Keep `community.patch` in the same export as the channel views. It preserves
the OpenPak mobile callback, the default Updates destination, the private
conversation return path after session expiry and the Pakka identity checks.
The Updates channel shows a separate author header for each post. Run
`node check-community.cjs "$export_dir"` with Node 22.18 or newer, followed
by `pnpm typecheck:only` in the prepared fluxer_app directory. The hosting
adapter still needs its pinned checks until the source build is deployed.

## Calendar details and export

Tab into the month once. Arrow keys move by day or week. Home and End
select Monday and Sunday. Page Up and Page Down keep the same date
where possible and stop at the last day of a shorter month. Enter opens
the day and focuses its heading. Back to month returns focus to the date.

Calendar preserves the separate lines in Pakka's public event details.
Each Splatoon 3 battle type, rule and stage pair gets its own paragraph.
The rotation link and public draft still use the slot start time.

Expand an agenda item for both local dates and the matching Games cover.
A game name must identify a unique catalogue entry after filtering by the
optional console suffix. Cover failures leave the schedule available.
**Subscribe to all games** offers a copyable public calendar URL with
optional 15-minute alarms. The link follows the selected game, including its console suffix, or all games when unfiltered. The client
doesn't read or write the player's calendar. Users paste the link into
their calendar app, which controls refresh and alarm delivery.

Event details derive OpenKart links from the matching game and numeric
cup ID. Wii U uses `/tournaments/{id}` and Switch uses `/mk8d/tournaments/{id}`.
Only a 12-digit code on the first tournament line can be copied. Splatoon 3
rotations link to OpenSplat when the slot ID matches the start time.
No destination is read from free text. Stale and ended entries omit these
actions.

A calendar download is a local iCalendar snapshot of one event. The file
contains its public event ID, title, game and UTC times. The 15-minute
display alarm is opt-in and only offered before its trigger time.
Expired feeds and ended events cannot be exported. No invitation is sent.

Run the grid regression check for artwork selection, UTF-8 line folding,
escaped event text, optional alarms, expired feeds and completed events.

The Updates layout mounts Welcome.tsx only for the OpenPak guild and signed-in
user. Copy Welcome.tsx and check-welcome.cjs to the same test directory as
check-cards.cjs and run `node check-welcome.cjs`. Its mock replaces only the
authenticated REST transport. The test uses no account or external links.

Calendar's **Share to OpenVerse** opens a public draft after a separate
review. Only the matching OpenVerse game ID and a validated mk8, mk8d or
s3 event reference leave the client. Keep these decimal IDs as strings,
verify each against the public communities API with `include_members=1`,
and check both editions and rotation times with `node check-cards.cjs`.

The Calendar toolbar keeps **Cup results** available even with an empty
or stale feed. It opens the public OpenKart Weekend Cups page without
passing account data, event text or tournament codes.

### Rotation squads

Web and desktop use the signed-in Fluxer transport for
`POST /users/@me/openpak/squads` after the player asks to find a squad on
a current or upcoming Splatoon 3 rotation. The server chooses the actor,
schedule, available modes and roster visibility. Refresh is manual.
No automatic recruitment, messages, game launch or console handoff.
Run `node check-cards.cjs` to exercise the controls with a simulated transport.
The server must also pass its native squad tests before rollout.

### Desktop tray

Apply tray.patch with the other overlays to a clean export. The tray uses
the existing handleOpenUrl controller path for the official Updates channel
and /channels/@me. Keep both IDs in sync with community.ts. The renderer
still handles login and channel access. Account entries use numbered labels,
the voice disconnect command omits the channel name and unread badges use
the translated dot tooltip regardless of count. The Windows ICO fallback
and macOS tray templates come from the same Community assets as the native
client. Verify packaged builds separately on each OS.

On Linux, use a temporary profile with a StatusNotifier host. Hide the
window, change the unread badge and check the tooltip, then open Updates
and Direct Messages from the menu. Confirm that Quit releases the tray.

### Account security

The account overlay keeps the Fluxer settings shell, section anchors,
streamer privacy gate, authorized apps, devices and blocked users. Password,
two-factor setup and deletion open the corresponding OpenPak account
sections in an external browser. These links carry no profile or session
parameters. Check the browser account before confirming a change.

After applying the overlay, run `node check-account.cjs "$export_dir"`
with esbuild and playwright-core on NODE_PATH and Chromium available.
The test renders the patched rows and search index at 320 and 1280 pixels
with stub buttons and English descriptors. It checks callbacks, not the
contents of the downstream dialogs. Test an authenticated session separately.

### Private support

The official Help forum keeps its thread list. Its notice opens the fixed
OpenPak Help URL in a separate browser tab or window without a referrer.
It requires the OpenPak origin, guild and forum IDs, forum type, View Channel
and the existing Fluxer forum history check. No thread details are included.
Run `node check-help.cjs "$export_dir"` with the account check dependencies
to exercise the wrapper with stub permissions and channel data.

Calendar opens on the month grid. Select a day for its agenda, then expand
an event for the full description and calendar actions. Missing artwork
uses a game initial. Back to month retains the date and game filter.

### Shared account pictures

The avatar patch uses Fluxer's animation check and prepares only global
account pictures after crop, Skip or direct selection. Valid PNG/JPEG up
to 4 MiB and 4096 pixels per side pass through. Other supported stills
become PNG at up to 512 pixels on the longest side. Per-guild avatars
and banners retain upstream behavior. An identity change discards pending
picker results. With playwright-core, esbuild and Chromium available,
run `node tool/fluxer-views/check-avatar.cjs "$export_dir"` after applying
the patches. Set CHROMIUM to override /usr/bin/chromium.
