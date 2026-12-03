# WeCom job notifications

Open **Settings → Channels → WeCom** and paste the webhook URL copied from a WeCom group bot. Save it, then use **Send test message** to verify delivery to the group. Use the same form to replace the webhook or remove it. The URL is stored in the operating system's secret store. The instance config keeps an opaque reference.

Under **Jobs**, open a job and turn on **Send WeCom completion notices**. A selected job sends one completion message per run when it succeeds (including a successful run that finds no work) or fails. The message includes the outcome, run ID and job title. Other job destinations continue to work. Transport errors are logged separately from job outcomes, with one send attempt per completion. A canceled or skipped run does not send a message.

Replacing the webhook uses the new destination for subsequent sends. Removing it pauses delivery for selected jobs. Their selection takes effect again when a webhook is saved.

WeCom is outbound only and is configured separately from personal WeChat.
