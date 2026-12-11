# Scarp Trademark Policy

The source code of Scarp is free software licensed under the
[GNU General Public License v3.0](LICENSE). **The license covers the code only.
It does not grant any rights to the Scarp name or logo.**

## What is covered

- The name **"Scarp"** used for a code editor, IDE or developer tool.
- The Scarp logo and app icon (`build/appicon.png`, `build/appicon.icon`,
  `build/darwin/icons.icns`, `build/windows/icon.ico` and their derivatives).
- The bundle identifier `dev.scarp.ide`.

These marks belong to Igor Fedianin ("the Owner").

## What you may do without asking

- Build and run Scarp from source for yourself or your organization.
- Say that your product is "based on Scarp", "a fork of Scarp" or "compatible
  with Scarp", as long as it is clear that it is not the official Scarp.
- Use the name and logo to refer to the official project in articles,
  tutorials, talks, reviews and package-manager listings that ship unmodified
  official releases.

## What requires a different name

If you distribute a **modified** version of Scarp (a fork), you must:

1. Give it a different name that is not confusingly similar to "Scarp".
2. Replace the logo and app icon with your own.
3. Change the bundle identifier (`CFBundleIdentifier` in
   `build/darwin/Info.plist`) and the update feed so your builds do not
   install over, or receive updates meant for, the official Scarp.
4. Not imply that your version is endorsed by, or affiliated with, the
   official Scarp project.

The GPLv3 still applies to your fork: you must keep the copyright notices
and publish your source code under the same license.

## Questions

If you are unsure whether your use is allowed, open an issue or contact the
Owner through GitHub (@fedigojs) before you publish.
