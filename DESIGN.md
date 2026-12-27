# Shipyard design

Shipyard answers two questions: is my app running, and if not, why? Every page
puts that answer first.

## Principles

- Lead with the outcome. A page title or status line says what happened before
  any detail.
- Show a fact once. If two values match, show one; if they differ, say so.
- Put the cause next to the failure: the reason, then the output, then the steps.
- Use plain words. Explain engine terms only when they change what to do next.
- Separate content with space and thin lines. Use a filled box only for failures
  and terminal output.

## Color

Tokens live in `apps/web/src/app/tokens.css`. Green means live or the main action,
red means failed, amber needs attention, and blue is in progress. Always pair
status color with an icon and a word.

Use `--border` for dividers and `--border-strong` for the edges of buttons,
inputs, and selects.

## Type

Geist for everything people read. JetBrains Mono only for IDs, commits, branches,
ports, paths, and output.

| Use                 | Size    | Weight |
| ------------------- | ------- | ------ |
| Page title          | 34px    | 600    |
| Page title, phone   | 27–30px | 600    |
| Status line         | 26px    | 600    |
| Section heading     | 17px    | 600    |
| Body                | 15px    | 400    |
| Labels and captions | 13px    | 400    |

Nothing is smaller than 13px.

## Layout

- Breadcrumbs name the real project and deployment, and replace "Back" links.
  Browser tab titles do the same.
- Main content sits beside a narrow column of settings. They stack on phones.
- Tables become two-line rows on phones, with no sideways scrolling.
- Corners are 6px. Controls are at least 44px tall.

## Patterns

- **Status line:** icon, state, and one sentence. It replaces separate route,
  container, and desired-release cards.
- **Steps:** one row per stage, with a bar sized by how long it took. It replaces
  the progress strip and the event timeline.
- **Output:** short local times, with the end of the log in view.
- **API status:** a dot and a label in the header, checked every 10 seconds. Phones
  show only the dot until the API is unavailable.
- **Links:** use the outward arrow only for links that leave Shipyard.

## Words

| Status            | Shown as                              |
| ----------------- | ------------------------------------- |
| `RUNNING`         | Live                                  |
| `SUPERSEDED`      | Replaced                              |
| `FAILED`          | Failed at build, start, health check… |
| `HEALTH_CHECKING` | Health check                          |

## Accessibility

- Text contrast is at least 4.5:1, and control borders at least 3:1, in both themes.
- Every control has a visible focus outline and works from the keyboard.
- Motion only shows that something is in progress, and stops with reduced motion.
