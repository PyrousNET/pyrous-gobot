# Set up the Discord adapter

The Discord adapter runs beside the existing Mattermost adapter in the same bot process. It uses the existing command and game triggers, settings URL, cache, and reminder scheduler. Discord commands are message commands such as `!help`; this adapter does not register Discord slash commands.

## 1. Create the bot user

1. Sign in to the [Discord Developer Portal](https://discord.com/developers/applications) with an account that can manage the Discord server where the bot will run.
2. Choose **New Application**, enter a name, and create it.
3. Open **Bot** and choose **Add Bot** if the application does not already have a bot. Discord creates a separate bot user for the application. You do not need to create or share a normal user account for the bot.
4. Under **Token**, choose **Reset Token** or **Copy** and store the bot token in your deployment secret store. Do not commit it or put it in the checked-in sample configuration.
5. Under **Privileged Gateway Intents**, enable **Message Content Intent**. The existing bot reads `!` and `$` message text, so Discord must send message content. No Server Members or Presence intent is needed.

Discord requires Message Content to be enabled in the Developer Portal for this adapter's message commands. Discord describes it as a privileged intent because it controls access to user-authored message content ([Discord intent guide](https://docs.discord.com/developers/events/gateway), [privileged intents](https://support-dev.discord.com/hc/en-us/articles/6207308062871-What-are-Privileged-Intents)).

## 2. Invite the bot to your server

1. In the Developer Portal, open **OAuth2 → URL Generator**.
2. Select the `bot` scope. The adapter uses text commands, so it does not need the `applications.commands` scope.
3. Grant these bot permissions:
   - **View Channels**
   - **Send Messages**
   - **Read Message History**
   - **Send Messages in Threads** (if you want the bot to reply in threads)
4. Open the generated URL and choose the server. The person authorizing the install needs **Manage Server** permission.
5. In that server, allow the bot to view and send messages in the channels where it should respond. Channel-specific overrides can further limit where it is active.

## 3. Configure the bot process

Keep the existing `ENV` and Mattermost configuration in place. Add the Discord token to the environment of the bot service:

```sh
DISCORD_BOT_TOKEN=<bot-token>
```

Optionally set a Discord channel for the existing `are you running?` debug check:

```sh
DISCORD_DEBUG_CHANNEL_ID=<channel-id>
```

You can copy a channel ID in Discord after enabling **User Settings → Advanced → Developer Mode**, then right-click the channel and choose **Copy Channel ID**. If `DISCORD_DEBUG_CHANNEL_ID` is unset, Discord debug-channel replies are disabled.

The Discord adapter reuses `bot.settings_url` from the selected `*_config.yml` file. It also shares the configured cache with Mattermost while keeping Discord user and game state in its own namespace. Restart or redeploy the service after adding the environment variable. The logs should include `Discord connected as <bot-name>`.

For a systemd service, add the token to the service's protected environment file and reference that file with `EnvironmentFile=`. For a container, inject it through the deployment platform's secret/environment configuration. Avoid putting the live token in `docker-compose.yaml` or a committed config file.

## 4. Verify the connection

In a channel where the bot has permission to read and send messages, try:

```text
!help
```

Then send the same command in a direct message to the bot. The reply should appear in the channel or DM where the command was sent. If the bot connects but does not respond in a server channel, check Message Content Intent and the channel's View Channel/Send Messages permissions first.

The adapter is enabled only when `DISCORD_BOT_TOKEN` is non-empty. Without it, the process continues to run the Mattermost adapter alone.
