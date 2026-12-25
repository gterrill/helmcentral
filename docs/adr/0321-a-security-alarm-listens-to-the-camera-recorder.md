# ADR 0321: A Security Alarm Listens to the Camera Recorder

## Status

Accepted (2026-12-24). Builds on
[ADR 0038](0038-alarms.md) (alarms, transports, the delivery queue, the
heartbeat), [ADR 0045](0045-web-push-secure-context-and-pwa-shell.md) (web push)
and [ADR 0040](0040-signalk-delegated-authentication.md) (login).

## Context

A camera recorder (NVR) aboard can already tell a person from a passing boat and
record what it saw. Its maker's phone app sends the alerts, through the maker's
cloud and Google's. The operator wants to turn the alarm on and off in
Helmcentral, get its alerts from Helmcentral, and use neither cloud.

Two findings at the boat on 2026-12-24 make that possible:

- **The recorder reports detections on the local network.** A Dahua NVR held one
  HTTP request open for three minutes, sending each detection as it started and
  stopped, with the channel and `ObjectType: Human`. It sent 37 heartbeats at the
  five seconds asked for.
- **It gives a picture on request,** a 313 kB JPEG, to the same limited user.

## Decision

### 1. The recorder detects and records; Helmcentral decides who hears about it

Zones, person detection and recording stay on the recorder and always run.
Helmcentral never changes a recorder setting. Turning the alarm off stops the
alerts, not the recording.

### 2. Three modes

| Mode | Cameras that raise an alarm |
|---|---|
| Off | none |
| Aboard | those the operator marks for it, such as the boarding points |
| Away | every camera set up |

- **Away waits 60 seconds** before it takes effect, for the crew to leave. Going
  from Aboard to Away, the Aboard cameras stay live throughout. Choosing Away
  again changes nothing, so nobody can keep restarting the wait.
- **Coming back has no grace period.** The crew turn the alarm off from a phone
  before they step aboard, or it alerts straight away.
- **The mode is saved.** After a power cut Helmcentral comes back in the mode it
  was in, and sends a message that it restarted while armed, naming any alarm
  still waiting to be acknowledged. A restart during the wait starts it afresh.
- **Arming is refused** without a PIN, a camera for that mode, ntfy, or a
  recorder that answers. It says which.

### 3. One alarm per camera, live until someone acknowledges it

A detection lasts seconds, so an alarm that cleared with it would be gone before
anyone looked. The first detection raises the alarm. More from the same camera
add to its count and send nothing; another camera raises its own. Acknowledging
ends the alarm, and the next detection raises a new one. Turning the alarm off
ends every security alarm.

An alarm is saved before it is sent, so a power cut between the two can't lose it.
Its time is when Helmcentral heard of it: the recorder's clock may be wrong.

The security controller is an `alarmProducer`, as the hot water heater and pumps
are. Its state is `alarm`, not `emergency`, which can't be acknowledged.

> **Person Detected**
> Swim platform at 2.14 AM.

### 4. A lost recorder is an alarm while armed

Thirty seconds without an event or heartbeat raises "Cameras Not Reachable". The
reader reconnects by itself, and the alarm clears when it does; acknowledging it
marks it seen. The recorder doesn't replay what it saw in between, so the alarm
log's raised and cleared times are the gap. For three minutes after Helmcentral
starts nothing is raised, because a recorder can take longer to start after a
power cut. The three minutes are a guess, to be timed at the boat.

A refused login is tried once, then not again until the operator saves the login:
repeated attempts can lock the recorder's account.

### 5. Turning it off takes a PIN

Login is off by default, so without one anyone on the boat's network could turn
the alarm off. Whatever `auth.mode` says, a PIN of at least six digits is needed
to:

- turn the alarm off, or go from Away to Aboard, which drops cameras;
- acknowledge a security alarm, from any screen;
- change the security settings, or the ntfy settings and token the alerts go out
  by.

Arming needs none. The security settings can't be changed while the alarm is on,
even with the PIN. The PIN is stored as a bcrypt hash that the secrets page can
neither read nor replace. Wrong attempts are slowed for everyone, not per
address, since an address can be forged on the boat's network; they never lock
the PIN for good. A forgotten PIN is reset by a command on the boat's computer,
never from a web page.

Helmcentral serves plain HTTP on the boat's network, where a listener could read
the PIN. Over `tailscale serve` it is encrypted.

### 6. The picture goes with the alert, and nowhere else

Helmcentral asks for one picture at once, while whoever it is may still be in it.
The text goes first, so a slow picture never delays it, and the picture follows
as a second message. The picture is never queued: if the
link is down, the text is retried about every minute and the picture is dropped.
The recorder still has the footage.

Alerts go out at ntfy's highest priority, which can sound through a phone's Do
Not Disturb if the phone allows it.

## What leaves the boat

| Channel | Who carries it | Picture |
|---|---|---|
| ntfy, the operator's own server | nobody else, over the operator's VPN | yes |
| ntfy.sh | ntfy.sh, and Google or Apple | never |

Security alerts go to ntfy alone, not to every channel that is on. Mate reads
through a cloud model, so it is given neither the pictures nor the security
alarms, and nor are watch reports or the heartbeat's alarm count. An iPhone or
iPad can't avoid Apple: iOS delivers a notification to a closed app only through Apple's service.

## What it can't do

- **Report its own silence.** Cut the boat's power or internet and no alert gets
  out. The heartbeat of ADR 0038 shows this only to something ashore that notices
  it stopped. An ntfy server aboard stops with the boat.
- **See that a zone was removed.** If someone turns a detection rule off on the
  recorder, it goes on sending heartbeats. A walk test is the only proof, so the
  settings show when each camera last detected someone.
- **Tell crew from intruder.**

It is a notification system, not a monitored alarm.

## What the recorder's events need

- `EventID` pairs a detection's `Start` with its `Stop`. Only a `Start` counts.
- `index` counts from 0; the recorder's own screens count channels from 1.
- `UTC` is the recorder's local time written as if it were UTC, and `RealUTC` is
  the true one. Helmcentral reads neither.
- Digest login only. Helmcentral never answers a request for Basic, which would
  send the password readable.

## First version

One Dahua recorder, the three modes, alarms in the existing list and log, ntfy
with a picture, the PIN, and "Cameras Not Reachable".

Left out: web push, schedules, arming by location, live video, sirens and
lights, other makes of recorder, publishing to the SignalK bus (where a buzzer
would sound), and a receiver ashore for the heartbeat.

## Not chosen

- **The maker's app and cloud.** It works, and is what the operator wants to stop
  relying on.
- **HelmCam as the go-between.** It already reads the cameras, but every update
  restarts it, and the alarm would then need two services up instead of one.
- **The recorder's own arm switch.** Helmcentral would need a login that can
  change the recorder, and disarming would stop events reaching the recording.
- **A rule on a SignalK path.** The engine's rules follow a value that rises and
  falls. This is an event that must stay until seen.

## Amendment, 2026-12-26: the switch is a dashboard tile

The Off / Aboard / Away switch moved from the top of the alarms panel to a
Security Alarm tile. It goes on any page the operator chooses, including a wall
display. A wall has no keyboard for the PIN, so there the tile could arm the
alarm but not lower it (the next amendment changes this). The alarm cards and
their Acknowledge stay in the panel.

## Amendment, 2026-12-26: a keypad for the PIN, on the wall too

The PIN prompt gained a keypad and is now mounted on wall displays, so a wall can
lower the alarm like any other screen. The text box stays for a real keyboard.

- **Idle cancel:** On a wall the prompt cancels itself after 30 seconds with no
  tap or keypress, so it never sits over the wall's pages. It does not cancel
  while a PIN is being checked. Other screens have no timeout.
- **No answer:** The tile gives up on a mode change after 15 seconds, so a
  dropped link cannot leave "Checking…" over the wall. The change may still have
  reached the boat, so the tile says to check the mode before trying again.
- **The screen's shape:** The prompt is drawn outside the wall's turned and
  scaled canvas, so it turns itself on a display mounted upside down, and it puts
  the keypad beside the box on a screen too short to stack them.
- **Wrong tries:** A wrong PIN tapped at the wall counts towards the same wait as
  any other, so it slows the PIN for every screen. Any device on the network can
  already do that, and we accept it.
