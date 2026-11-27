# Personal Client Page

[English](client.md) | [Русский](client.ru.md)

Your administrator provides a private page under `/client/`. It is your workspace
for device connections, not just a place to download a configuration.

## Manage Your Devices

![Personal user page](images/en/client.png)

Set a password or sign in for full access. Within your administrator's access
policies, you can create named connections on allowed servers and delete your
existing connections. The page shows the remaining connection allowance.

Use separate connections for different devices, for example Phone and Laptop.
This lets you delete an old device's connection without replacing credentials
on your other devices. If a configuration is disclosed, delete that connection
and create a replacement, then import it on the intended device.

The VPN server disables a deleted connection when it receives the change from
LazGate. If it is unreachable, this happens after communication resumes.
Creating a new connection does not disable the old one.
Basic page access does not grant connection-management
rights; use full access with a password.

## Connect a Device

![Creating a device connection](images/en/client-create.png)

1. Open the private link and complete the requested login verification.
2. Choose a connection and a supported client.
3. Follow the application link if installation is needed.
4. Import the offered configuration, subscription or profile.
5. Connect in the VPN application and verify access.

Formats vary by protocol and client. A subscription refresh and a one-time file
import behave differently: imported files generally need to be replaced manually
when server settings change. Do not send private configurations to unrelated
online converters.

Hysteria subscriptions provide current configuration when the client refreshes
them. Supported clients can use the built-in All, Telegram and Social AI routing
profiles. Profile availability and domain-routing behavior are client-specific;
these profiles are not promised identically for Amnezia or every MASQUE client.

For MASQUE, the page offers formats available for the server settings:
an Apple system profile (`.mobileconfig`) or JSON for a compatible client.
The Apple profile uses built-in system networking to send TCP and UDP connections
through the server without a separate VPN app.

## Access and Preferences

The login challenge asks for a consecutive range of four characters, wrapping
around the end when necessary. Each new challenge uses a random start; it expires
after five minutes. Request a new challenge after expiration; there is no automatic
replacement while you are entering an answer.

Where enabled, the page offers password and recovery controls. Keep recovery
information private. User-page recovery does not reset an administrator account.

Language and light/dark/system theme choices are available for the current user.
System mode follows the device preference. See [language and appearance](settings.md#language-and-appearance).

## FAQ

**Can I share the link or QR?** Treat either as private access material. Share only
with the intended user; a screenshot can disclose usable credentials.

**The page opens but the VPN does not connect.** Use the application selected
on the connection page and import the configuration again or refresh the
subscription. If the error persists, send its text to the administrator,
not the complete private configuration.

**The server changed its address/settings.** Refresh the subscription or import the
new configuration as instructed by the administrator. Not every client refreshes
automatically.

**LazGate is unavailable. Does the VPN stop?** Existing issued credentials can
continue to work on the VPN node. The page, new downloads and subscription refresh
need LazGate to be reachable.

**Why is a connection missing?** It may have been blocked/deleted or excluded by
the selected configuration profile. Ask the administrator to check access.
