<script setup lang="ts">
import { uiText } from '@shared/uiText';
</script>

<template>
  <div class="apple-relay-help">
    <p>{{ uiText('Use iOS, iPadOS or macOS 26 or later to switch between installed profiles. No separate application is needed.') }}</p>
    <h3>iPhone / iPad</h3>
    <ol>
      <li>{{ uiText('Open this page in Safari. Expand the configuration below, tap Download .mobileconfig and allow the profile download.') }}</li>
      <li>{{ uiText('Open Settings and tap Profile Downloaded. If it is not shown, go to General > VPN & Device Management and select the downloaded profile.') }}</li>
      <li>{{ uiText('Review the profile, tap Install and enter your device passcode if prompted. Install only a profile from a service you trust.') }}</li>
    </ol>
    <h3>Mac</h3>
    <ol>
      <li>{{ uiText('Download the .mobileconfig file below and open it.') }}</li>
      <li>{{ uiText('Open System Settings > General > Device Management, select the downloaded profile and install it. On older macOS versions, look for Profiles under Privacy & Security.') }}</li>
    </ol>
    <h3>{{ uiText('Using the connection') }}</h3>
    <p>{{ uiText('Each configuration installs a separate profile named after the connection and routing profile. Enable only one of these profiles at a time in the system relay settings. A VPN icon is not required for the relay to work.') }}</p>
    <p>{{ uiText('Telegram and Social AI send matching domains through the server and other connections directly. Connections made directly to IP addresses are not matched by these profiles. All sends supported connections through the server, except local domain names.') }}</p>
    <p>{{ uiText('To stop using this connection, remove its profile in VPN & Device Management on iPhone or iPad, or Device Management on Mac. To update the settings, download and install the profile again; it is not a subscription that refreshes automatically.') }}</p>
    <div class="inline-actions">
      <a href="https://support.apple.com/en-gb/102400" target="_blank" rel="noopener noreferrer">{{ uiText('Apple instructions: iPhone and iPad') }}</a>
      <a href="https://support.apple.com/guide/mac-help/mh35561/mac" target="_blank" rel="noopener noreferrer">{{ uiText('Apple instructions: Mac') }}</a>
    </div>
  </div>
</template>

<style scoped>
.apple-relay-help h3 { font-size: 14px; margin: 16px 0 8px; }
.apple-relay-help li { margin-bottom: 8px; }
</style>
