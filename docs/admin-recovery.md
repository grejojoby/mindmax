# Recovering access and data

| Situation | What to do |
| --- | --- |
| A person forgot their password | An administrator opens Settings → People → **Reset** and gives them the one-time password; they choose a new one at sign-in. |
| The only administrator forgot their password | On the server: `docker compose exec app /mindmax reset-password -email ADDRESS`, or natively `sudo -u mindmax sh -c 'set -a; . /etc/mindmax/mindmax.env; /usr/local/bin/mindmax reset-password -email ADDRESS'`. It prints a one-time password, signs that account out everywhere, and asks for a new password at the next sign-in. |
| The secret key (`MINDMAX_SECRET_KEY`) is lost | Notes and files are unaffected. Saved provider keys can no longer be read: set a new secret key, restart, and enter the provider keys again in AI settings. |
| Data was damaged or deleted | Notes in the Trash can be restored from Trash; earlier versions from a note's History. For anything else, restore the last paired backup ([operations.md](operations.md)); `mindmaxctl restore` takes a safety backup first. |
| An import went wrong | Settings → Import → **Undo import** moves exactly the notes it created to the Trash (and removes a project it created). |
| An agent change was wrong | Open the proposal in the Agent area and **Undo** it, within 7 days. |
| A share or link should stop working | Stop sharing in the note's Share panel (or Settings → Projects → Share… for a project); it takes effect on the next request. |
| Upgrade failed | Migrations run in one transaction: an interrupted upgrade leaves the database as it was. Fix the cause and run it again, or go back to the previous image and the backup taken before upgrading ([operations.md](operations.md), [linux.md](linux.md)). |
