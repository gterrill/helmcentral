# Set up the security alarm

This is how to get an alert on your phone when one of the boat's cameras sees a
person. [Security alarm](../features/security-alarm.md) explains what it does.

## Before you start

You need three things:

- **A Dahua recorder that detects people.** On the recorder, give each camera an
  intrusion rule for people only, and leave it on day and night.
- **A login for Helmcentral on the recorder.** Make a new user that can view the
  cameras and can't change anything.
- **ntfy, switched on in Settings → Alarms.** To get pictures, use your own ntfy
  server. See [Run your own ntfy server](run-your-own-ntfy-server.md).

## 1. Set the PIN

1. Open **Settings → Security alarm**.
2. Tap **Set PIN**, enter 6 to 12 digits twice, then tap **Save PIN**.

Do this first. Until there's a PIN, anyone on the boat's network can set one.

## 2. Connect the recorder

1. Under **Camera recorder**, enter its address on the boat's network, then the
   user name and password you made for Helmcentral.
2. Under **Cameras**, tap **Add camera** for each one. Enter the channel number
   the recorder shows for it, and a name you'd recognise at 02:00, such as "Swim
   platform".
3. Tick **Watch in Aboard too** for the cameras that should watch while you're
   on board, such as the ones on the boarding points.
4. Tap **Save** and enter the PIN.

## 3. Try it

1. Walk past each camera, then look at **Settings → Security alarm** again. Each
   camera should show when it last saw someone.
2. Add the **Security Alarm** tile to a page, and choose **Away**. Wait for the
   minute to pass.
3. Walk past a camera. Your phone should get the alert, then the picture.
4. Choose **Off** and enter the PIN.

Do it again after dark, because a camera can miss at night what it sees by day.

## Let it sound at night

In your phone's settings for the ntfy app, allow it to override Do Not Disturb,
and let it run in the background. The alert is sent at the highest priority.

## If you forget the PIN

You can't reset it from a web page, so that nobody else can either. On the
computer Helmcentral runs on, run the command that matches how you installed it.

If you run Helmcentral in Docker, use your container's name:

```bash
docker exec helmcentral ./helmcentral reset-security-pin
```

If you installed it with the install script, it runs as a service, so the
command needs the service's user and data folder:

```bash
sudo -u helmcentral HELMCENTRAL_STATE_DIR=/var/lib/helmcentral /usr/local/bin/helmcentral reset-security-pin
```

The command prints the database it cleared. If it says it can't find the
database or the key, it was looking in the wrong place, and your PIN is still
set. Run it again with the service's environment, as above.

Then set a new PIN straight away in **Settings → Security alarm**. The alarm
stays in the mode it was in.
