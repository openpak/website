"""Apply the OpenPak Linux identity to an exported Fluxer source tree."""
from pathlib import Path
import shutil
import sys

assets = Path(__file__).resolve().parents[2] / "assets/images"
root = Path(sys.argv[1])
desktop = root / "fluxer_desktop"
common = desktop / "src/common"
app = root / "fluxer_app/src"
edits = {}

def update(file, pairs):
    text = file.read_text()
    for before, after in pairs:
        if text.count(before) != 1:
            raise SystemExit(f"Review {before!r} in {file}")
        text = text.replace(before, after)
    edits[file] = text

def stable(file, values):
    update(common / file, [(f"stable: '{a}'", f"stable: '{b}'") for a, b in values.items()])

stable("DesktopIdentity.ts", {
    "Fluxer": "OpenPak Community",
    "app.fluxer": "org.openpak.community",
    "app.fluxer.FluxerDesktop": "org.openpak.community",
    "fluxer": "openpak-community",
    "fluxer_global_shortcuts": "openpak_community_global_shortcuts",
})
stable("UserDataPath.ts", {"fluxer": "openpak-community"})
update(common / "Constants.ts", [
    ("stable: 'fluxer'", "stable: 'org.openpak.community'"),
    ("stable: 'https://fluxer.com/download'", "stable: 'https://openpak.org/downloads'"),
    ("STABLE_APP_URL = 'https://web.fluxer.app'", "STABLE_APP_URL = 'https://community.openpak.org'"),
])
# OpenPak uses Fluxer's standard browser code flow. Its custom scheme
# is registered locally but is not a supported Fluxer handoff return URI.
update(desktop / "src/main/IpcHandlers.ts", [
    ('import {APP_PROTOCOL, DESKTOP_APP_ORIGIN,', 'import {DESKTOP_APP_ORIGIN,'),
    ('returnUri: () => (app.isDefaultProtocolClient(APP_PROTOCOL) ? `${APP_PROTOCOL}://handoff` : null),', 'returnUri: () => null,'),
])
# Route bug reports to the team that ships this build.
update(root / "fluxer_common/js/fluxer-instance-bootstrap/src/OfficialInstance.ts", [
    ("'https://feedback.fluxer.com'", "'https://openpak.org/help'"),
])
update(app / "app/Routes.ts", [
    ("(RuntimeConfig.isSelfHosted() ? null : OFFICIAL_FEEDBACK_URL)", "OFFICIAL_FEEDBACK_URL"),
])
update(app / "features/app/config/I18nDisplayConstants.ts", [
    ("'support@fluxer.com'", "'contact@openpak.org'"),
    ("'weblate.fluxer.tools'", "'openpak.org/help'"),
    ("DESKTOP_ENTRY_NAME = 'Fluxer';", "DESKTOP_ENTRY_NAME = 'OpenPak Community';"),
    ("'Fluxer Canary'", "'OpenPak Community Preview'"),
])
update(app / "features/user/components/modals/tabs/component_gallery_tab/MarkdownTab.tsx", [
    ("<support@fluxer.com>", "<contact@openpak.org>"),
])
for metadata in (desktop / "packaging/linux").glob("*.metainfo.xml"):
    lines = metadata.read_text().splitlines(keepends=True)
    links = {"bugtracker": "https://github.com/openpak/community-desktop/issues",
             "homepage": "https://openpak.org", "contact": "https://openpak.org/help",
             "vcs-browser": "https://github.com/openpak/community-desktop"}
    result = []
    for line in lines:
        if '<url type="' in line and 'fluxer' in line:
            kind = line.split('<url type="')[1].split('"')[0]
            if kind not in links:
                continue
            line = f'    <url type="{kind}">{links[kind]}</url>\n'
        result.append(line)
    edits[metadata] = "".join(result)
update(desktop / "src/main/Menu.ts", [
    ("'https://github.com/fluxerapp/fluxer'", "'https://github.com/openpak/community-desktop'"),
    ("...(usesOfficialInstance()", "...(OFFICIAL_FEEDBACK_URL"),
    ("openExternalDeduped('https://fluxer.com')", "openExternalDeduped('https://openpak.org')"),
])
update(desktop / "electron-builder.config.cjs", [
    (f"{key}: '{old}'", f"{key}: '{new}'") for key, old, new in [
        ("productName", "Fluxer", "OpenPak Community"),
        ("linuxOptDirName", "Fluxer", "openpak-community"),
        ("artifactProductName", "Fluxer", "OpenPak Community"),
        ("appId", "app.fluxer", "org.openpak.community"),
        ("linuxPackageName", "fluxer", "openpak-community"),
        ("linuxDesktopId", "app.fluxer.FluxerDesktop", "org.openpak.community"),
    ]
] + [("linuxDesktopId: 'org.openpak.community',\n\t\tlinuxComment: 'Instant messaging and VoIP',\n\t\tprotocolScheme: 'fluxer',",
      "linuxDesktopId: 'org.openpak.community',\n\t\tlinuxComment: 'OpenPak games and community chat',\n\t\tprotocolScheme: 'org.openpak.community',")])
update(app / "features/app/config/ProductConstants.ts", [("PRODUCT_NAME = 'Fluxer'", "PRODUCT_NAME = 'OpenPak Community'")])
update(app / "features/ui/components/icons/FluxerWordmark.tsx", [
    ("DEFAULT_APP_SHELL_BRANDING, resolveAppShellBranding", "resolveAppShellBranding"),
    ("productName !== DEFAULT_APP_SHELL_BRANDING.productName", "productName !== 'Fluxer'"),
    ("const productName = resolved.productName;", "const productName = resolved.productName === 'Fluxer' ? 'OpenPak Community' : resolved.productName;"),
])
icon = "/assets/openpak-community.png"
description = "Find players, follow games and chat with friends on OpenPak."
update(app.parent / "index.html", [
    ("<title>Fluxer</title>", "<title>OpenPak Community</title>"),
    ('apple-mobile-web-app-title" content="Fluxer"', 'apple-mobile-web-app-title" content="OpenPak Community"'),
    ("Fluxer is a free and open source instant messaging and VoIP chat app built for friends, groups, and communities.", description),
    ('sizes="32x32" href="{{STATIC_CDN_ENDPOINT}}/web/favicon-32x32.png"', f'sizes="512x512" href="{icon}"'),
    ('sizes="180x180" href="{{STATIC_CDN_ENDPOINT}}/web/apple-touch-icon.png"', f'href="{icon}"'),
])
static = app.parent / "scripts/build/rspack/static-files.mjs"
source = static.read_text()
icons_start = source.index("icons: [")
icons_end = source.index("],", icons_start) + 2
update(static, [
    ("\t\tname: 'Fluxer',", "\t\tname: 'OpenPak Community',"),
    ("short_name: 'Fluxer'", "short_name: 'OpenPak'"),
    ("Fluxer is a free and open source instant messaging and VoIP platform built for friends, groups, and communities.", description),
    (source[icons_start:icons_end], f"icons: [{{src: `${{cdn}}{icon}`, sizes: '512x512', type: 'image/png', purpose: 'any'}}],"),
    ("${cdn}/web/mstile-150x150.png", "${cdn}" + icon),
    ("compilation.emitAsset('manifest.json',", """compilation.emitAsset('assets/openpak-community.png', new sources.RawSource(fs.readFileSync(new URL('../../../openpak-community.png', import.meta.url))));
                    compilation.emitAsset('manifest.json',"""),
])
for file, text in edits.items():
    file.write_text(text)
shutil.copyfile(assets / "openpak-mark.svg", app / "media/images/fluxer-logo-color.svg")
icons = desktop / "build_resources/icons-stable"
for file in [*icons.glob("*x*.png"), icons / "icon.png"]:
    shutil.copyfile(assets / "tray/stable/openpak-community.png", file)
shutil.copyfile(assets / "tray/stable/openpak-community.png", app.parent / "openpak-community.png")
for scale in ("", "@2x"):
    shutil.copyfile(assets / f"tray/stable/CommunityTrayTemplate{scale}.png", icons / f"FluxerTrayTemplate{scale}.png")
shutil.copyfile(assets / "tray/stable/icon.ico", icons / "icon.ico")
