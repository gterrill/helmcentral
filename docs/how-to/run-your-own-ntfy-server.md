# Run your own ntfy server

Helmcentral sends alarms to your phone through ntfy. The free public server at
ntfy.sh works with no setup, but anyone who guesses your topic's name can read
your alarms there. That includes a security alarm saying someone's aboard while
the boat is empty. Helmcentral also never sends a security alarm's picture to
the public server. A server of your own, on the same computer as Helmcentral,
fixes both. Only the people you give an account can read it, and the pictures
come through.
[Alarms: Getting told](../features/alarms.md#getting-told) covers the other ways
an alarm can reach you.

These steps use ZimaOS. Any home server that runs Docker apps works the same
way, with its own folder in place of `/DATA/AppData`.

You need three things:

- **The computer Helmcentral runs on:** It has to be able to run a second
  Docker app.
- **Tailscale on that computer and on your phone:** It's how the phone reaches
  the server when you're away from the boat. In these steps the computer's
  Tailscale name is `boat-server.your-tailnet.ts.net`. Use your own, which the
  Tailscale app shows under **Machines**.
- **The computer's address on the boat's network:** Such as `192.168.1.10`.
  Helmcentral uses it to reach ntfy, so alarms still go out when the internet
  link is down.

## 1. Install the server

1. On the computer, make the folder `/DATA/AppData/ntfy/config`.
2. In it, make a file called `server.yml` with this in it, with your own
   Tailscale name in the first line:

   ```yaml
   base-url: "http://boat-server.your-tailnet.ts.net:8080"
   auth-file: "/var/cache/ntfy/user.db"
   auth-default-access: "deny-all"
   cache-file: "/var/cache/ntfy/cache.db"
   attachment-cache-dir: "/var/cache/ntfy/attachments"
   ```

   Here's what each line does:

   - `base-url`: The address your phone uses. ntfy builds each picture's
     download link from it, so it has to be an address the phone can reach away
     from the boat.
   - `auth-file` and `auth-default-access`: Nobody can read or send anything
     without an account, so a guessed topic name gets a stranger nowhere.
   - `cache-file`: Keeps recent alarms through a restart, so a phone that was
     out of reach catches up when it's back.
   - `attachment-cache-dir`: Lets the server take pictures and charts. Without
     it, alarms arrive with no picture.

   On an iPhone, add `upstream-base-url: "https://ntfy.sh"` as well. An iPhone
   only wakes the ntfy app for a message through the public server. With this line, your
   server tells ntfy.sh that a message is waiting, and the phone fetches it
   from your server. ntfy.sh never sees the alarm or the picture. An Android
   phone doesn't need it.
3. Add ntfy as a custom app. On ZimaOS that's **App Store → Custom Install →
   Import**, with this file:

   ```yaml
   services:
     ntfy:
       image: binwiederhier/ntfy
       container_name: ntfy
       command: serve
       ports:
         - "8080:80"
       volumes:
         - /DATA/AppData/ntfy/config:/etc/ntfy
         - /DATA/AppData/ntfy/cache:/var/cache/ntfy
       restart: unless-stopped
   ```

   If something else on the computer already uses port 8080, change the first
   `8080` here and the port in `base-url` to a free one.
4. Start the app, then check that it's up. Open
   `http://boat-server.your-tailnet.ts.net:8080/v1/health` in a browser. It
   should show `"healthy":true`.

## 2. Make the accounts

You make two accounts. One lets Helmcentral send to your topic, and the other
lets your phone read it. Because the phone's account can only read, a lost phone
can't be used to send fake alarms.

Choose a topic name first, such as `boat-alarms`. Then run these on the
computer, in a terminal or over ssh. Each `user add` asks you for a password.

1. Make Helmcentral's account and give it a token:

   ```sh
   docker exec -it ntfy ntfy user add helmcentral
   docker exec -it ntfy ntfy access helmcentral boat-alarms write-only
   docker exec -it ntfy ntfy token add helmcentral
   ```

   The last command prints a token starting `tk_`. Keep it for the next step.
2. Make the phone's account:

   ```sh
   docker exec -it ntfy ntfy user add phone
   docker exec -it ntfy ntfy access phone boat-alarms read-only
   ```

## 3. Point Helmcentral at it

1. Open **Settings → Alarms**.
2. Under **Notifications**, tick **ntfy (phone push)**.
3. Set **Server** to the computer's address on the boat's network with the
   port, such as `http://192.168.1.10:8080`. Use this address rather than the
   Tailscale name, because the Helmcentral app can't always look up a Tailscale
   name.
4. Set **Topic** to your topic name.
5. Choose **Save** in the bar across the top. If the security alarm has a PIN,
   enter it when you're asked, since the security alarm depends on these
   settings.
6. Now paste the token into **Access token** and choose **Save** again. It
   takes a second save because saving a new server clears any token saved
   with it, including one pasted in the same save.

## 4. Set up the phone

1. Install **ntfy** from the Play Store or the App Store.
2. In the app, open **Settings → Manage users** and add a user:
   - **Service URL:** `http://boat-server.your-tailnet.ts.net:8080`
   - **Username:** `phone`
   - **Password:** the one you gave the phone's account
3. Tap **+** to subscribe. Enter your topic name, tick **Use another server**
   and enter the same service URL.
4. Allow ntfy through Do Not Disturb in the phone's notification settings.
   Emergencies and security alarms go out at ntfy's highest priority, and this
   lets them sound at night.
5. In the ntfy app's settings, set **Auto download attachments** to a size
   rather than **Never**, so the picture is there when you open the alarm.

On an Android phone, two more settings keep the alarms coming when the phone
has been asleep for a while:

- **Tailscale always on:** In **Settings → Network & internet → VPN**, tap the
  cog next to Tailscale and turn on **Always-on VPN**. Without Tailscale the
  phone can't reach the server away from the boat.
- **No battery limits:** In **Settings → Apps**, set the battery use of both
  ntfy and Tailscale to **Unrestricted**.

## 5. Try it

Choose **Send Test** at the top of the Notifications panel in **Settings →
Alarms**. The panel should show **NTFY ok**, and the test should appear on your
phone within a few seconds.

If it doesn't, here's what to look at:

- **NTFY failed, with "ntfy returned status 403" in Settings → Logs:** The
  server turned Helmcentral away. The token is missing, or the `helmcentral`
  account can't send to that topic. Check that the topic name in Helmcentral
  matches the one in the `ntfy access` command exactly.
- **NTFY ok, but nothing on the phone:** The phone can't reach the server, or
  it's subscribed to a different topic. Check that Tailscale is connected on
  the phone, then open the service URL's `/v1/health` page in the phone's
  browser.
- **The alarm arrives with no picture:** `attachment-cache-dir` or `base-url`
  is missing from `server.yml`, or the phone can't reach the address in
  `base-url`. Restart the ntfy app after any change to `server.yml`.

Once ntfy works, any alarms that couldn't get through before are sent again as
their next retry comes round, so expect a few at once.
