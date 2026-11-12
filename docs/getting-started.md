# Create your Mindmax account

Open [Mindmax](http://127.0.0.1:9766) and choose **Create your account**.

For the first account, obtain a one-time setup key from your server. In the
Mindmax project directory, run:

```sh
docker compose exec app /mindmax setup-key
```

If you use the external database environment file, run:

```sh
docker compose --env-file .env.external exec app /mindmax setup-key
```

Copy the key into the account form. Enter your name, email, a password of
15–128 characters, and a name for your workspace, then choose **Create account**.
You will be signed in automatically. Keep your password in your password manager;
password recovery is not available yet. Email identifies your local account; this
step does not send email or create an account with an external service.

The key proves access to the server, expires after 24 hours, and works only before
the first account exists. Running the command again replaces an unused key. Once
setup succeeds, additional first-account creation and key generation are disabled.

On later visits, use **Sign in** with the same email and password. **Sign out**
revokes that browser's session. Accounts and workspace details survive container
restarts because they are saved in PostgreSQL.

For a native build, set `MINDMAX_DATABASE_URL` as described in
[development](development.md), run `dist/mindmax migrate`, then
`dist/mindmax setup-key` and `dist/mindmax serve`.

## What you can use now

This build supports first-account setup, sign-in, sign-out, and your account and
workspace overview. Note editing, imports, meetings, AI search, team invitations,
and password recovery remain planned work. The landing page identifies those
features as upcoming.

## Another port or domain

Set `MINDMAX_PUBLIC_URL` to the exact address you open in the browser, for example
`https://notes.example.com`. Use an origin only, without a path. Recreate the app
after changing configuration. Outside localhost, HTTPS is required: terminate TLS
at your reverse proxy and preserve the original `Host` header. Mindmax does not
trust forwarded headers to decide whether cookies are secure.

For a different local port, update both `MINDMAX_HTTP_PORT` and
`MINDMAX_PUBLIC_URL` (for example `http://127.0.0.1:9876`). With no public URL set,
the app accepts `http://127.0.0.1:9766` and `http://localhost:9766`.

If setup fails, confirm the server is connected, use the latest unexpired key,
and retry. If an account already exists, sign in instead. Server credentials and
your account password are separate; do not enter a PostgreSQL password in the form.
