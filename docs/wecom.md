# WeCom Intelligent Bot chat

MisterMorph can reply to an approved user's WeCom direct message or to a bot
@mention from an approved user in an approved group. It connects to
`wss://openws.work.weixin.qq.com` over outbound TLS. The WeCom outbound group
webhook uses separate settings. Bot chat starts disabled.

## Admin setup

1. Create an **Intelligent Bot** in the WeCom admin console. Select **API mode**
   and **Long connection**. Save the Bot ID and Secret somewhere secure. Add the
   bot to the internal group you want to use.
2. Gather the exact WeCom user IDs and group chat IDs. Use the enterprise user
   directory for user IDs and the WeCom `chatid` of the intended bot group.
   These values are case-sensitive. If you use a diagnostic client to establish
   the IDs, capture only `from.userid` and `chatid` from the intended callback
   and disconnect it before enabling MisterMorph. Use one connected instance per
   Bot ID.
3. In MisterMorph Console, open **Settings → Channels → WeCom**. Enter the Bot ID
   and Bot Secret. The Console saves the Secret in system secret storage and
   displays it as a stored credential. On a headless host without access to
   that storage, supply `MISTER_MORPH_WECOM_CHAT_SECRET` through the Console
   process's environment.
4. Add the allowed user IDs and group chat IDs, one per line. An empty user
   list denies all chat. An empty group list denies group chat while allowing
   approved users to send direct messages. Both lists must match for a group
   @mention to run.
5. Turn on **Enable Intelligent Bot chat** and save. In **Settings → Runtime**,
   look for **WeCom**. If it reports rejected credentials, verify the Bot ID
   and replace the Secret. If it reports a replaced connection, stop the other
   instance and restart this runtime.

Settings live under `wecom.chat` in the [example config](../assets/config/config.example.yaml).
The [WeCom protocol reference](https://developer.work.weixin.qq.com/document/path/101463)
and [Tencent's setup guide](https://www.tencentcloud.com/zh/document/product/1316/84454)
describe long connections, callbacks and replies.

## Two-message live smoke test

1. As an approved user, send the bot a DM saying `Reply with DM-OK.` Confirm
   that the working indicator becomes one final response in that DM.
2. As the same user, select the bot from the @mention menu in an approved
   group and send `Reply with GROUP-OK.` Confirm that the working indicator
   becomes one final response in the group.

WeCom sends group message callbacks for bot @mentions. MisterMorph accepts text
from those callbacks and uses the originating callback to update the reply in
place. The channel keeps up to eight completed turns per conversation in
memory until the runtime restarts. It scopes each DM to the bot and user and
each group to the bot and group.

Callback claims are stored in the local inbox before any reply or agent work.
On disconnect, the channel cancels in-flight turns and reconnects with backoff.
A written reply with no receipt may already have reached WeCom, so the channel
keeps the claim and sends no replacement. Send a new message to retry an
interrupted turn. The channel runs up to eight outstanding turns at once and
handles each conversation in order. If the bot is at capacity, wait for an
active reply to finish and send a new message. The reply budget is up to five minutes,
bounded by the configured agent timeout.
