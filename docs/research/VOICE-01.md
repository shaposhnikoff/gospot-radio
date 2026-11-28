# VOICE-01: talking to BrandMeister from the browser

Russian version: [VOICE-01.ru.md](VOICE-01.ru.md) · Issue: [#10](https://github.com/shaposhnikoff/gospot-radio/issues/10) · Backlog: [../BACKLOG.md](../BACKLOG.md#voice-01)

Research only, no product code. Researched on 2026-11-28 from the GoSpot sources (`main` at `7e253e5`), the g4klx sources (MMDVMHost `c145bc8`, DMRGateway `d75d466`), vendor pages and community projects. Each answer says how sure it is. "Verified" means a primary source or code was read. "Reported" means secondary sources only. "Not verified" means no evidence was found.

## Summary

1. **Yes, but only with a vocoder.** Every way into BrandMeister carries DMR AMBE+2 (rate 33, 72 bits per 20 ms). BrandMeister does not take PCM or Opus from a hotspot, and Hoseline cannot transmit. Something on our side has to encode AMBE+2.
2. **Use a hardware AMBE-3000 USB dongle (about US$110).** AMBE+2 is still under patent (US 8,359,197, active until 2028-05-20). md380-emu also contains copyrighted radio firmware. GoSpot must not ship a software encoder.
3. **Send the audio through the hotspot's own path.** The board inserts the frames between MMDVMHost and DMRGateway, as if they came from RF, with the operator's DMR ID on the hotspot's slot. A second software client to the BM master is not an option: BrandMeister prohibits Homebrew/MMDVM connections from software without an RF module.
4. **The browser side is the easy part.** Capture the microphone on the HTTPS admin, send 8 kHz PCM over the admin WebSocket (the Hoseline relay in reverse), and use press-and-hold PTT with a time-out. It is half duplex, admin only, with one talker at a time and an audit log.
5. **Recommendation: build it as an optional feature for boards that have a dongle.** First run a proof of concept: replay pre-encoded AMBE into TG 9990 (Parrot) through DMRGateway on a test board. The full feature is about 3 to 5 developer-weeks. The main open risk is BrandMeister policy, so ask BM support before release.

## 1. Codec: where AMBE+2 comes from

### What DMR needs

A DMR voice burst lasts 60 ms and carries three AMBE+2 frames. Each frame is 20 ms of speech: 49 information bits, or 72 bits after FEC. Six bursts (A–F) form a 360 ms superframe. Bursts B–E carry the embedded LC. DVSI calls this AMBE+2 3600/2450 "rate 33". DMRGateway's own voice prompts are stored as 9-byte (72-bit) frames, three per burst (`DynVoice.cpp`: `AMBE_LENGTH = 9U`, header ×3 → bursts → terminator ×2). An encoder that produces 72-bit FEC frames can feed the network directly. One that produces 49-bit frames needs the FEC added, and the MMDVMHost and DMRGateway sources have that code (GPL-2.0). *Verified (source code).*

### Options

| Option | What it is | Fits GoSpot? |
|---|---|---|
| **AMBE-3000 USB dongle** (DVSI USB-3000, DVMEGA DVstick 30, NWDR ThumbDV, N5BOC LSDV3000) | A genuine DVSI chip behind an FTDI USB serial port, usually at 460 800 baud. It encodes 8 kHz 16-bit PCM into 72-bit rate-33 frames. DVSI says the device "requires no up-front licensing fees or royalties". | **Yes.** It is the legal and documented path, and DVSwitch, DroidStar, BlueDV and openSPOT4 Pro all use the same kind of chip. *Verified (DVSI page, vendor pages).* |
| **AMBEServer** (UDP, default port 2460) | A small daemon that exposes an AMBE-3000 dongle on the network using DVSI packet frames. Analog_Bridge supports it, and network-attached boards exist (for example the ZUM AMBE Server). | **Optional.** The board can talk to a dongle on another machine with the same packet protocol. *Reported.* |
| **md380-emu** | Travis Goodspeed's emulator. It links the code of a Tytera MD380 firmware image (`firmware.o`) and runs it natively on ARMv7 or under qemu-user. It can decode (`-d`) and encode (`-e`). DVSwitch ships it. | **No.** The binary contains copyrighted Tytera/DVSI firmware, and AMBE+2 is still patented (below). Quality is reported as usable, but no measurement was found. *Verified (md380tools Makefile and emulator source); quality not verified.* |
| **OP25 half-rate encoder** (KA1RBI, 2016–2017) | A software AMBE half-rate encoder, used by `dv_tx.py` for D-STAR/YSF/DMR transmit. | **No.** It has the same patent problem, and its DMR quality is unknown. *Reported.* |
| **blip25-mbe** (Rust, MIT, alpha) | A clean-room MBE/IMBE/AMBE+2 implementation, including AMBE+2 3600×2450 encoding. Its own notice says AMBE+2 is patented until 2028-05-20. | **No, not before 2028.** Worth watching. *Verified (PyPI page).* |
| **mbelib / mbelib-neo** | Decoder only (DSD, SDRTrunk lineage). | **No.** It cannot encode. *Reported.* |
| **Licensed software vocoders** (DVSI's AMBE+2 libraries, DSP Innovations' DMR vocoder) | Commercial code. DSPINI's datasheet requires both a DSPINI code licence and a DVSI technology licence. | **No.** These are licensed per product and do not fit an open project. *Verified (DSPINI datasheet).* |
| **A network that accepts other audio** | See below. | **No general path.** |

**Patent status.** US 8,359,197 B2 "Half-rate vocoder" (DVSI, filed 2003-04-01) is listed by Google Patents as *active, adjusted expiration 2028-05-20*. Two independent community sources (the kb9mwr patent list and the blip25-mbe notice) name it as the patent that covers AMBE+2 half-rate. The older MBE/IMBE patents expired between 2009 and 2022. Whether that patent covers DMR's AMBE+2 is the community's reading, not a legal opinion. *Status and dates verified, coverage reported.*

### Does BrandMeister accept anything but AMBE?

- **Homebrew / MMDVM protocol** (what DMRGateway speaks): DMRD packets of 55 bytes that carry a raw 33-byte DMR burst. In voice bursts that payload is AMBE. *Verified (MMDVMHost `DMRNetwork.cpp`, protocol notes).*
- **Simple External Application and Open DMR Terminal** (BrandMeister's own Rewind protocol over UDP): these also carry "triple AMBE frames of mode 33". BrandMeister's `DigestPlay` tool plays news bulletins into a talkgroup from **pre-encoded AMBE**. It documents making the file with DVSI's `usb3kcom.exe` and rate words `0x0431 0x0754 0x2400 0x0000 0x0000 0x6F48`. SEA credentials have to be requested from the country's BM administrator. *Verified (DigestPlay and callrec READMEs); the Rewind details are from search excerpts of the BM wiki.*
- **Hoseline** is receive only. BM transcodes on its side, and GoSpot's relay receives μ-law (`panel/hoseline.go`, message 20). The public Hoseline page, checked 2026-11-28, defines only these spotter message types: `GROUP_JOIN/LEAVE/RESET`, `CALL_START/DROP/END/AUDIO/ALIAS/METER` and `SYSTEM_RESCUE`. None of them sends audio upstream, and `getUserMedia` appears there only as an iOS audio-unlock trick. *Verified (page script).*
- **Mumble and Zello.** BrandMeister Core has had a Mumble integration since 20220310-120737, and BM transcodes on its side. A BM wiki page named "Zello" also exists, but its content was not read. The Mumble bridge logs in to a Mumble server as `bridge-<profile ID>` with a server password, passes only the first talker (no mixing), and falls back to the TG ID plus the Mumble user name as talker alias when no DMR ID matches. This is a BM-side bridge to a specific server and talkgroup. Nothing found shows that an individual hotspot owner can use it as a voice API. *Reported (search excerpts; the BM wiki blocks automated fetches, so the pages could not be read in full).*
- **BM API v2** (`api.brandmeister.network/v2/`, which GoSpot uses for profiles) has no voice endpoint that we know of. *Not verified, nothing found.*

**Conclusion:** no BrandMeister interface we can use takes browser audio. The board has to produce AMBE+2.

### What others do

- **openSPOT (SharkRF).** The openSPOT4 **Pro** has "a genuine AMBE® vocoder chip" for hardware transcoding and call-audio playback in its web interface. The standard openSPOT4 has no chip and converts in software only between modes that share a codec. Talking without a radio is done with the **SharkRF Link app** (Android, iOS, Windows, Linux, macOS), not with the web page. SharkRF says "the transceiver functionality is only supported by the openSPOT4 Pro". So the app sends audio to the device, and the device's AMBE chip encodes it. The app-to-device audio format is not published. The openSPOT3 also has a built-in AMBE chip for cross-mode transcoding (added in firmware v12). We found no evidence that any openSPOT can transmit from the browser itself. *Verified (SharkRF product pages and manual); the link codec was not verified.* GoSpot's equivalent is browser = Link app, USB dongle = the 4 Pro's chip.
- **DroidStar** (Android/desktop). It connects directly to BM over the MMDVM protocol with the BM hotspot security password. It encodes with any AMBE USB dongle (ThumbDV, DVstick 30, DVSI) or a user-supplied "vocoder plugin". On ARM it can be built with the md380 vocoder (`USE_MD380_VOCODER`). The author ships no software vocoder and tells users to license one themselves. *Verified (README excerpts).*
- **DVSwitch.** `Analog_Bridge` converts PCM (USRP protocol, used for example by DVSwitch Mobile) to and from AMBE through md380-emu, a DV3000 serial dongle or AMBEServer. `MMDVM_Bridge`, a radio-less MMDVMHost derivative, connects to BM directly or through DMRGateway. Both are distributed as binaries. *Reported.*
- **redfast00 brandmeister-dmr-sea.** BM SEA → AMBE → md380-emu → Mumble, receive only. The author warns that it is easy to misconfigure so that unlicensed users can transmit. *Verified.*

## 2. Path into the network

Current layout (image templates `image/stage-mmdvm/00-install/files/*.ini`): MMDVMHost `[DMR Network]` sends to DMRGateway at `127.0.0.1:62031` and listens on `62032`. DMRGateway `RptAddress/RptPort=127.0.0.1:62032`, `LocalPort=62031`, `[DMR Network 1]` is the BM master with the hotspot's 9-digit ID and password, and the TG rewrites target slot 2.

In current g4klx code this local link is a stripped-down Homebrew: `DMRD` (55 bytes), `DMRG`/`DMRA` (GPS and talker alias), `DMRP` (ping) and `DMRB` (beacon), with no login. DMRGateway drops every packet whose source is not exactly `RptAddress:RptPort` (`CUDPSocket::match`, address *and* port by default). *Verified (source).* GoSpot currently ships the Pi-Star PS4 builds of these binaries (`radio/build-deb`), which may speak an older variant of the link. **Not verified: capture it on gospot3 before writing code.**

### Options

| Path | How | Verdict |
|---|---|---|
| **A. Inject through the hotspot's own path (recommended)** | A small board daemon (`gospot-voice`) sits on the local link: MMDVMHost → `gospot-voice` → DMRGateway, and back. It forwards every packet unchanged. During a browser call it adds DMRD voice frames toward DMRGateway as if MMDVMHost had received them from RF. DMRGateway applies its rewrites and sends them to BM under the hotspot's own peer ID and login. | One BM connection, existing credentials and rewrite rules, and the traffic comes from a hotspot that has an RF module. Cost: the daemon sits in the DMR path while the feature is on. |
| A′. Patch DMRGateway | Add a second local "RF" input socket to DMRGateway. GoSpot plans to build radio binaries from pinned g4klx sources anyway. | Cleaner at runtime, but it means carrying a patch on a third-party daemon. Keep it as a fallback if the proxy proves fragile. |
| B. An additional DMRGateway network | `[DMR Network N]` entries are outbound connections to masters. Their traffic goes to the repeater, that is to RF. DMRGateway does not route network to network. | **Does not work.** It would put the voice on RF, not on BM. |
| C. A separate Homebrew client to BM (second ESSID, same password) | What DroidStar and MMDVM_Bridge do. | **Not recommended.** The BM wiki says Homebrew/MMDVM connections "are reserved for repeaters and hotspots with an onboard radio (RF) module" and that "software or appliances without onboard radio modules that imitate" these protocols "are prohibited" and may stop working. *Reported (search excerpts of the BM wiki).* |
| D. Open DMR Terminal (Rewind) | BM's protocol for IP terminals: one stream, terminal registration, push service. | Possible in the long run. The spec is marked DRAFT and registration is unclear. AMBE is still required. |
| E. Mumble via BM | Browser → board Mumble client (Opus) → a Mumble server that BM bridges to a TG. | No vocoder needed, but it needs a BM-side bridge per talkgroup, bypasses the hotspot, and its availability to users is unknown. |

### Details for path A

- **Frames.** Send a voice LC header (FLCO group call, source = operator ID, destination = TG, BPTC(196,96) with the RS(12,9) CRC mask), then 60 ms bursts A–F with the voice sync in A and the embedded LC in B–E, then a terminator with LC. Each DMRD carries the sequence number, source, destination, the hotspot ID, the slot/call/frame-type byte and a per-call stream ID. Reference code: MMDVMHost and DMRGateway (`DMRFullLC`, `DMREmbeddedData`, `BPTC19696`, `RS129`, `DMRSlotType`, `Sync`, `DynVoice`). Port it to Go with golden vectors from those sources.
- **Pacing.** The board sends one burst every 60 ms from a jitter buffer (start after 2–3 bursts) and never in bursts of packets. If the dongle falls behind or audio stops, it sends silence frames, then the terminator.
- **Slot and arbitration.** A simplex hotspot uses TS2 (`Duplex=0`, `Slot2=1`). The talkgroups the operator can choose come from DMRGateway's RF→network rewrites for BM. The first stream wins on the slot. Browser PTT is refused while an RF or network call is active on that slot, or within the hang time after it. While the browser holds the slot, the daemon drops RF frames from MMDVMHost on that slot and tells the UI that a local RF station was blocked. Network→RF traffic passes through unchanged. BM does not echo a peer's own stream back.
- **IDs.** The source is the operator's 7-digit DMR ID from Configuration (MMDVMHost `[General] Id`). The peer is the hotspot's 9-digit ESSID from DMRGateway. Whether BM checks the source ID against the hotspot owner was **not verified**.
- **Talker alias.** This is optional. BM shows the alias from the embedded LC (FLCO 4–7). Send the operator's callsign, no more than the alias fits. Do not invent a "via web" tag, because it would only show on some radios.
- **Failure isolation.** When the feature is off, the INI ports stay as they are and `gospot-voice` is not in the path. When it is on, the Configuration page moves MMDVMHost's `GatewayPort` and DMRGateway's `RptPort` to the daemon. Then the daemon is as critical as DMRGateway: a systemd unit with `Restart=always`, and a crash means DMR stops until it restarts.

## 3. Browser side

- **Secure context.** `getUserMedia` exists only in secure contexts. On insecure pages `navigator.mediaDevices` is `undefined` (MDN). The operator page (`:8789`, HTTP) cannot capture the microphone, and that is the right place for the restriction anyway. The HTTPS admin (`:8788/manage/`) can. Its certificate is self-signed (`gospot-wizard-secrets`). After the user accepts the warning, Chromium and Firefox are reported to treat the page as secure. That was **not verified on gospot3 for every browser**. Test `isSecureContext` and microphone access in Chrome, Firefox, Android Chrome and iOS Safari. iOS Safari and WebSocket over an untrusted certificate is the case most likely to fail.
- **Headers.** The admin CSP (`panel/wizard.go`: `script-src 'self'`, `connect-src 'self'`) already allows a same-origin worklet module and `wss:`. Hoseline works the same way. There is no `Permissions-Policy` header, so the microphone defaults to `self`. Nothing needs to change.
- **Capture.** `getUserMedia({audio: {echoCancellation, noiseSuppression, autoGainControl}})` → `MediaStreamAudioSourceNode` → AudioWorklet. Capture at the device rate and downsample to 8 kHz in the worklet (low-pass, then decimate). Do not connect the stream into an `AudioContext({sampleRate: 8000})`, because Firefox has refused to connect nodes across sample rates (a known limitation; re-check during implementation). Cut 20 ms frames of 160 samples.
- **Transport.** A same-origin `wss` WebSocket under `/manage/api/voice`. It reuses the Hoseline relay's `wsUpgrade`, the `sameOrigin` check and the admin's TLS plus Basic Auth. Send binary frames of S16LE (128 kbit/s) or μ-law (64 kbit/s; the decoder already exists in `hoseline.ts`) and small JSON control frames (`ptt-start {tg}`, `ptt-end`, and from the board `granted`, `busy`, `tot`, `error`). Do not use Opus: the board would need a decoder, the LAN has bandwidth to spare, and AMBE dominates the quality anyway.
- **Latency budget** (estimate, not measured): capture and worklet 10–20 ms, framing 20 ms, LAN under 5 ms, board jitter buffer 120–180 ms, AMBE-3000 encode about 20 ms plus about 32 ms algorithmic delay (DSPINI's figure for AMBE+), then board → BM 20–80 ms. That is about 0.2–0.35 s from mouth to the BM master, and 0.5–1 s to a listener on a distant repeater. Both are normal for DMR.
- **PTT and half duplex.** Press and hold the button with pointer events (`pointerdown` / `pointerup` / `pointercancel`, no context menu, `touch-action: none`), with Space as an optional desktop key. Show a "Transmitting TG X, 00:12" banner, a level meter and a time-out timer (default 120 s, then the call is forced to end). Losing focus, hiding the page, closing the socket or a dropped frame stream all end the call. Do not offer VOX: it would turn the feature into a way to bridge audio, which BM forbids. During a call, mute Hoseline playback or leave it muted.
- **Mobile.** Android Chrome is expected to work. iOS Safari has getUserMedia since 11 and AudioWorklet since 14.5. A locked screen or a background tab stops capture, which ends the call. Self-signed certificates need extra steps there. Both are **to be tested, not verified**.

## 4. Rules

- **Licence.** The person speaking must be a licensed amateur, and the voice goes out under their own callsign and DMR ID. Other people's repeaters transmit it on RF worldwide. RadioID.net issues DMR IDs only to licensed amateurs and now verifies them yearly. National rules on remote operation differ, so the operator must check their own. GoSpot cannot verify a licence. It can only bind the feature to the configured callsign and ID and say so on screen.
- **Who may transmit.** Only someone logged in to the HTTPS admin, which is the hotspot owner. The operator page (HTTP, no login) must never transmit. One talker at a time across all sessions.
- **BrandMeister policy.**
  - Traffic must enter through a hotspot that has an RF module (path A). A radio-less software peer is prohibited (path C).
  - Peer bridging and analog bridges are not allowed: no automated sources, no relay of another audio input, no VOX, live microphone only.
  - BM admins may still object to IP-originated voice through a hotspot. The same thing works today with the openSPOT4 Pro and the Link app, but **ask BM support before releasing it**.
- **Access control.** The feature is disabled by default. Enabling it is an explicit Configuration switch with a warning, and it requires a detected dongle. On first use per browser, a confirmation states the callsign, DMR ID and slot, followed by a microphone permission prompt. Other limits:
  - the TG list is limited to the BM talkgroups DMRGateway routes to BM, and private calls are refused;
  - each call has a time-out (TOT);
  - at most N calls per 10 minutes (suggested 20), with a short cool-down after a forced end;
  - admin CSRF and origin checks apply to the socket.
- **Logging.** One journal line per call: start and end time in UTC, the admin user and client IP, source ID, TG, slot, duration, and the reason it ended (released, TOT, busy, error). No audio is recorded. The log appears in the admin log viewer.

## 5. Hardware and cost

| Device | Chip / link | Price seen | Notes |
|---|---|---|---|
| DVMEGA DVstick 30 | AMBE-3000, USB 2.0 | US$109.95 (Gigaparts, on backorder); £83–100 (Hamradio UK) | A common DVSwitch and BlueDV choice. |
| N5BOC LSDV3000 | AMBE codec, USB-C, FTDI | US$109 (Tindie, out of stock when checked) | Sold as able to work as an AMBE server with a Pi. |
| NWDR ThumbDV | AMBE-3000, FTDI, 460 800 baud (230 400 on early units) | US$119.95 (old listing) | Current availability **not verified**. The last reports we found are from 2018–2019. |
| DVSI USB-3000 | The manufacturer's own | Price on request | No up-front licence fees or royalties. |
| AMBEServer box (ZUM AMBE Server, others) | AMBE-3000 over Ethernet or Wi-Fi | not verified | For a dongle somewhere else on the LAN. |
| GPIO boards (DV3000 Pi board, DVMEGA AMBE shield) | AMBE-3000 on a UART | — | **Unsuitable.** The MMDVM modem HAT already uses the Pi's GPIO UART (`/dev/ttyAMA0`). |

- **Connecting it.** Any USB port on a Pi 2, 3 or 4, as a `/dev/ttyUSB*` FTDI device. Use a stable `udev` name (`/dev/gospot-ambe`) and add the radio user to the `dialout` group. 460 800 baud easily carries one rate-33 channel: about 330 bytes of PCM in and 9 bytes out every 20 ms, roughly 7 ms on the wire. The Pi 2's USB hub is shared with Ethernet. That is fine at this rate, but use a powered hub if the dongle browns out.
- **CPU load on a Pi 2** (estimates, not measured). With a dongle, the board only runs the WebSocket, the 8 kHz framing, serial I/O and DMR framing: about 1–3 % of one Cortex-A7 core. A software encoder (not recommended) would be roughly one AMBE+2 encoder at about 60 MIPS on a DSP, by DSPINI's Blackfin figure. md380-emu runs firmware written for a 168 MHz Cortex-M4. On a 900 MHz Cortex-A7, one stream is expected to use well under one core. No measured figure was found.

## 6. Recommendation

**Build it only with a hardware vocoder: an AMBE-3000 USB dongle or an AMBEServer on the LAN. Inject through the hotspot's own DMRGateway path, admin only.** Do not ship or document a software AMBE+2 encoder while US 8,359,197 is in force (until 2028-05-20). After that, consider a clean-room encoder such as blip25-mbe as a no-dongle option.

### Architecture

1. **`gospot-voice` daemon (Go, in `gospot-radio`).** It owns the dongle and the local DMR link. It runs as the radio user, and its systemd unit is enabled only when the feature is enabled.
2. **Vocoder driver.** DVSI packet protocol over serial, or the same protocol over UDP for AMBEServer: reset, set rate 33 with the DMR rate words, PCM 160 samples in, 9 bytes out. It checks the chip at start and reports `ambe: ready/absent/error` to the panel.
3. **DMR framer.** LC header, superframe with embedded LC and talker alias, terminator, DMRD packing, paced at 60 ms. It is tested against vectors from MMDVMHost and DMRGateway.
4. **Local-link proxy.** Transparent forwarding between MMDVMHost and DMRGateway, slot arbitration (first stream wins, RF blocked while the browser transmits), and a status counter of blocked calls.
5. **Panel endpoint `/manage/api/voice`.** It runs after TLS, Basic Auth and the origin check. A single-talker lock, a TG whitelist, TOT, rate limits and the audit journal live here, and it talks to `gospot-voice` over a local Unix socket.
6. **Admin UI.** A "Talk" panel next to Hoseline in the admin only: TG picker, press-and-hold PTT, level meter, TOT countdown, busy and error states, and the first-use confirmation.
7. **Configuration.** An enable switch plus the dongle device or AMBEServer address. It writes the port change to both INIs and restarts MMDVMHost and DMRGateway, with the editors' usual stale-form and rollback checks.
8. **Docs and tests.** OPERATION, ARCHITECTURE and TROUBLESHOOTING in both languages; fixture tests for the proxy and framer; an RF acceptance run on gospot3 with TG 9990.

### Effort (rough, one developer)

| Task | Days |
|---|---|
| Capture and decode the PS4 MMDVMHost↔DMRGateway link on gospot3 | 1 |
| DMR framer in Go plus golden-vector tests | 4–5 |
| AMBE-3000 serial and AMBEServer driver plus tests (with a real dongle) | 2–3 |
| Proxy, arbitration, systemd unit, INI port management in Configuration | 4–6 |
| Panel WebSocket endpoint, lock, TOT, rate limit, journal | 2–3 |
| Admin UI (capture worklet, PTT, meter, states), desktop and mobile checks | 3–4 |
| Field test on gospot3 (TG 9990, RF and Hoseline), QA evidence, docs in both languages | 3–4 |
| **Total** | **19–26 days ≈ 4–5 weeks** |

Risks:

- BrandMeister policy objection; ask first.
- The PS4 binaries speak a different local link variant; capture it first.
- No dongle in stock.
- iOS Safari with a self-signed certificate.
- Jitter and pacing on a loaded Pi 2.
- The daemon becomes part of the DMR path while the feature is on.

### Minimal proof of concept (about 3–5 days, no product code in the panel)

1. On a PC, encode a WAV file to rate-33 AMBE with a dongle (DVSI's `usb3kcom` with the rate words above, or a tiny serial script). This avoids any vocoder code on the board.
2. Write a stand-alone Go tool, `voice-poc`, that turns the `.ambe` file into DMR voice frames (header, superframes, terminator). It sends them as DMRD to DMRGateway on a **test board with MMDVMHost stopped**: it binds `127.0.0.1:62032`, which is DMRGateway's `RptPort`, and sends to `62031`. No INI change or proxy is needed.
3. Target TG 9990 (BM Parrot) on TS2. Success means the Parrot replays the recording on the hotspot's RF (after restarting MMDVMHost) and on Hoseline TG 9990, and BM's Last Heard shows the operator's ID through the hotspot's peer.
4. Second step: add live input. Use the browser on the HTTPS admin → WebSocket → `voice-poc` → dongle on the board → DMRGateway, still against TG 9990.

## Open questions

1. **BrandMeister policy.** Is IP-originated voice through a hotspot's own peer (path A) acceptable to BM? Ask BM support or the national master admin before release.
2. **BM Mumble and Zello.** Can an individual hotspot owner use them as a voice entry, and for which talkgroups? The BM wiki pages could not be read in full (bot protection).
3. **Open DMR Terminal.** Is the spec current, and does it require a registration step that GoSpot could use?
4. **The local link in the shipped PS4 binaries** (and later in g4klx builds from pinned sources). Capture it on gospot3.
5. **Does BM check the source ID** against the hotspot owner's ID?
6. **Browsers.** Do microphone access and `wss:` work on the self-signed HTTPS admin in Chrome, Firefox, Android Chrome and iOS Safari?
7. **Dongles.** Which ones are available now and at what price (ThumbDV status, DVSI USB-3000 price)?
8. **Measurements.** CPU load and latency on a Pi 2 were estimated, not measured.
9. **Remote-operation rules** in the operator's country.

## Sources

GoSpot (local, `main` `7e253e5`):

- `panel/hoseline.go`, `dashboard/src/Hoseline.svelte`, `panel/brandmeister.go`, `panel/wizard.go` (CSP)
- `image/stage-mmdvm/00-install/files/MMDVM-Host.ini`, `image/stage-mmdvm/00-install/files/DMRGateway.ini`
- `radio/build-deb` (shipped binaries), `dashboard/debian/gospot-wizard-secrets` (self-signed TLS)

g4klx sources:

- MMDVMHost `DMRNetwork.cpp` (commit `c145bc8`): <https://github.com/g4klx/MMDVMHost>
- DMRGateway `MMDVMNetwork.cpp`, `UDPSocket.cpp`, `DynVoice.cpp`, `DMRGateway.ini` (commit `d75d466`): <https://github.com/g4klx/DMRGateway>

BrandMeister:

- Bridging rules: <https://help.brandmeister.network/bridges/bridging-to-brandmeister/>
- Homebrew protocol page (read only through search excerpts): <https://wiki.brandmeister.network/index.php/Homebrew_repeater_protocol>
- Open DMR Terminal (search excerpts): <https://wiki.brandmeister.network/index.php/Open_DMR_Terminal_Protocol>
- Mumble (search excerpts): <https://wiki.brandmeister.network/index.php/Mumble>
- Zello: <https://wiki.brandmeister.network/index.php/Zello>
- Hoseline: <https://wiki.brandmeister.network/index.php/Hoseline>, <https://help.brandmeister.network/last-heard-dash/hoseline/>, <https://hose.brandmeister.network/> (page script read 2026-11-28)
- GitHub repositories: <https://github.com/BrandMeister> (DigestPlay, callrec, TokenService)
- ESSID and hotspot security: <https://manuals.sharkrf.com/openspot4/en/homebrew-mmdvm-connector.html>, <https://news.brandmeister.network/?p=647>

SharkRF:

- <https://www.sharkrf.com/products/sharkrf-link-app/>
- <https://www.sharkrf.com/products/openspot4/learn-more/>
- <https://manuals.sharkrf.com/openspot4/en/cross-modes.html>
- <https://manuals.sharkrf.com/openspot3/en/cross-modes.html>
- <https://www.sharkrf.com/products/openspot3/changelog/>

Vocoders and patents:

- <https://patents.google.com/patent/US8359197B2/en>
- <https://www.qsl.net/kb9mwr/projects/dv/codec/patents.txt>
- <https://pypi.org/project/blip25-mbe/0.2.1/>
- <https://www.qsl.net/kb9mwr/projects/dv/codec/DSPINI.Datasheet.DMR.Vocoder.pdf>
- <https://www.dvsinc.com/products/usb_3k.shtml>
- md380-emu: <https://github.com/travisgoodspeed/md380tools/tree/master/emulator>
- OP25 encoder: <https://gitea.osmocom.org/op25/op25/commit/7214bc2614c5573b4b4e360c9b1a73b415cd2652>, <https://lists.osmocom.org/hyperkitty/list/op25-dev@lists.osmocom.org/thread/L77HXEVGULMFUBRVQ44YV2GSD45TPGRP>
- mbelib-neo: <https://github.com/arancormonk/mbelib-neo>

Clients and bridges:

- DroidStar: <https://github.com/nostar/DroidStar>
- DVSwitch: <https://github.com/DVSwitch/Analog_Bridge>, <https://github.com/DVSwitch/MMDVM_Bridge>, <https://www.qsl.net/kb9mwr/projects/dv/multi/MMDVM_Bridge.pdf>
- AMBEServer: <https://github.com/ea4aoj/AMBEServer>
- redfast00 bridge: <https://redfast00.github.io/2020-building-a-brandmeister-dmr-bridge.html>, <https://github.com/redfast00/brandmeister-dmr-sea>

Hardware:

- <https://www.gigaparts.com/dvmega-dvstick-30.html>
- <https://www.hamradio.co.uk/dvmega-dvstick-30-pd-8694>
- <https://www.tindie.com/products/n5boc/ambe-digital-voice-hardware-codec-lsdv3000>
- <https://www.pa7lim.nl/ambepage/>
- <https://github.com/Tom-McDermott/gr-ThumbDV>
- <https://www.worldwidedx.com/threads/thumbdv-usb-vocoder-for-digital-modes-available-for-order.178137/latest>

Browser:

- <https://developer.mozilla.org/en-US/docs/Web/API/MediaDevices/getUserMedia>
- <https://caniuse.com/mdn-api_mediadevices_getusermedia_secure_context_required>
- <https://chromium.org/Home/chromium-security/deprecating-powerful-features-on-insecure-origins>

Licensing of DMR IDs: <https://news.brandmeister.network/category/dmr-news/> (RadioID.net annual verification)

Not reachable: the BrandMeister wiki is behind bot protection (Anubis), and an attempt to bypass it was declined. Claims taken from its pages come from search-engine excerpts and are marked as reported. The DL5ABM 2026 BM talk (<https://www.darc.de/fileadmin/filemounts/distrikte/p/Distrikt_P/Vortr%C3%A4ge/DL5ABM_BM-TP-2026-02-public.pdf>) was read, but it covers TETRA and Hytera RoIP and adds nothing for DMR voice entry.
