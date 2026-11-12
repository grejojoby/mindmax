# Account onboarding storyboard

Design reference for review; no behavior or performance is implied by the mockup.

1. **First visit:** after session status confirms setup is required, Getting started presents one clear Create your account action. A status lookup failure instead offers a retry and never assumes setup is needed.
2. **Account setup:** the user enters their name, email, password, workspace name, and one-time setup key. Expandable instructions explain how to obtain the key on the server. Inline validation and a submission error preserve entries; pending state prevents duplicate submissions.
3. **Signed in:** successful setup opens the real account and workspace details with a short readiness checklist. Notes, imports, meetings, and AI are identified as upcoming. Sign out returns to the session check.
4. **Returning:** if setup is complete but the user is signed out, show email and password sign-in. An invalid login or connection failure is explained without clearing the form.

The layout keeps the navigation compact and the content readable at narrow widths. Labels, focus, password visibility, errors and pending states must be usable by keyboard and assistive technology. Dark mode follows the same hierarchy.
