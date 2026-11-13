# Account onboarding storyboard

Updated 13 November 2026: browser-only setup, as requested. Reviewed removal of the key field and server instructions; the four-field form leads directly to Create account.

1. **First visit:** after session status confirms setup is required, Getting started presents one clear Create your account action. A status lookup failure instead offers a retry and never assumes setup is needed.
2. **Account setup:** the user enters their name, email, password, and workspace name directly in the browser. The first successful account becomes the installation owner and closes initial setup. A live password character count and field-specific error explain the 15–128 character requirement. After an invalid submission, focus returns to Password; the message updates while typing and clears when valid. Other entries are retained and Create account can be retried. Pending state prevents duplicate submissions.
3. **Signed in:** successful setup opens the real account and workspace details with a short readiness checklist. Notes, imports, meetings, and AI are identified as upcoming. Sign out returns to the session check.
4. **Returning:** if setup is complete but the user is signed out, show email and password sign-in. An invalid login or connection failure is explained without clearing the form.

The layout keeps the navigation compact and the content readable at narrow widths. Labels, focus, password visibility, errors and pending states must be usable by keyboard and assistive technology. Dark mode follows the same hierarchy.
