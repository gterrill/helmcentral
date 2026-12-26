# Security alarm

The security alarm tells your phone when one of the boat's cameras sees a
person. You turn it on and off in Helmcentral, and the alerts come from
Helmcentral, so you don't need the camera maker's app or cloud.

It needs a Dahua camera recorder on the boat's network that can tell a person
from a passing boat, and [ntfy](alarms.md#getting-told) for the alerts. [Set up
the security alarm](../how-to/set-up-the-security-alarm.md) has the steps.

## The three modes

Once a camera is set up, add the **Security Alarm** tile to a page, and use it
to turn the alarm on and off. Put it on the page your phone opens too, since
you turn the alarm off from the phone before you step aboard. It works on a
wall display too, including turning the alarm off. A Floorplan tile can show the
same switch: turn on **Show the security alarm switch** in its settings.

| Mode | Which cameras raise an alarm |
| --- | --- |
| **Off** | None. The recorder still records. |
| **Aboard** | The ones you've marked **Watch in Aboard too**, such as the boarding points. |
| **Away** | Every camera you've set up. |

- **Leaving:** Away starts after 60 seconds, so that you have time to get off.
  If you go from Aboard to Away, the Aboard cameras keep watching during that
  minute.
- **Coming back:** There's no waiting time. Turn the alarm off on your phone
  before you step aboard, or it goes off straight away.
- **After a power cut:** Helmcentral comes back in the mode it was in. If the
  alarm was on, it sends you a message that it restarted, with any alarm nobody
  has acknowledged yet.

If something would stop an alert getting through, Helmcentral won't turn the
alarm on, and it says what's wrong. That's the case when there's no PIN, no
camera for that mode, ntfy is off or the recorder isn't answering.

## The PIN

A PIN of 6 to 12 digits stops anyone else on the boat's network turning the
alarm off. You need it to:

- turn the alarm off, or go from Away to Aboard
- acknowledge a security alarm, on any screen
- change the security settings, or the ntfy settings the alerts go out by

Turning the alarm on doesn't need it.

When Helmcentral asks for the PIN there's a keypad under the box, so you can
tap it in on a touchscreen with no keyboard. On a wall display the prompt closes
if you leave it untouched for 30 seconds, so that it doesn't stay over the
pages, and nothing is changed.

After five wrong PINs, everyone has to wait 30 seconds between tries, and your
phone gets a message. The wait applies to the right PIN too, but it never locks
you out for good.

## What you get

- **One alarm for each camera:** The first time a camera sees someone, you get
  **Person Detected** with the camera's name and the time. The alarm stays until
  someone acknowledges it. If the same camera sees them again meanwhile, the
  card counts it and your phone stays quiet.
- **A picture:** It follows the alert as a second message. If the link is down,
  Helmcentral tries the alert again about every minute, without the picture. The
  recorder still has the footage.
- **Do Not Disturb:** The alert goes out at ntfy's highest priority. Your phone
  can let it sound through Do Not Disturb, if you allow that for ntfy.
- **Movement Detected:** Now and then the recorder reports something that
  Helmcentral can't read the details of. It raises the alarm anyway, without
  claiming it was a person.

If the recorder stops answering for 30 seconds while the alarm is on, you get
**Cameras Not Reachable**. It clears by itself once the recorder answers again.
For the first three minutes after Helmcentral starts, it gives the recorder time
to start up too. If the recorder refuses its login, you get **Camera Login
Refused**. Helmcentral doesn't try that login again until you've entered it
again in Settings, because repeated tries can lock the recorder's account.

## Who sees it

- **Alerts:** They go to ntfy only, not to your other notification channels.
- **Pictures:** They only go to your own ntfy server. Helmcentral never sends
  one to the public ntfy.sh server.
- **Mate:** Mate isn't told about security alarms, and neither are watch reports
  or the heartbeat.

## What it can't do

- **It can't tell you that the boat has lost power or internet.** Nothing gets
  out then. A heartbeat to something ashore is the only way to notice.
- **It can't tell crew from an intruder.** In Away, anyone in view sets it off.
- **It can't tell that a detection rule was switched off on the recorder.** Walk
  past each camera now and then. **Settings → Security alarm** shows when each
  one last saw someone.

It tells you, but it isn't a monitored alarm: nobody else is watching.
