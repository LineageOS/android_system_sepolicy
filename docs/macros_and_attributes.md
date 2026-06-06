# Macros and Attributes

## Using Attributes
Attributes are heavily utilized by the build system for Treble compatibility.
*   **Versioning:** At compile time, platform public types used in vendor policy are automatically
    translated into versioned attributes (e.g., `type_<VERSION>`).
*   **Grouping:** Use attributes when multiple types share the same property (e.g., `appdomain`). Do
    not create an `is_an_app()` macro for every type.
*   **Service Access Control:** Use predefined attributes (e.g., `app_api_service`,
    `vendor_service`) to grant access to services instead of granting permissions to concrete types.
    This centralizes access control and makes it easier to audit.
*   **Public Attributes Caution:** Permissions granted to a public attribute automatically apply to
    all types mapped to it. Audit public attribute modifications heavily.

## Using Macros
*   **Shorthand Permissions:** Prefer standard `*_file_perms` macros (e.g., `rw_file_perms`,
    `r_file_perms`) for typical file access to prevent missing necessary secondary permissions like
    `open` or `getattr`. However, preserve manually listed raw permissions if they are deliberately
    narrow to maintain strict least privilege (e.g., IPC file descriptor passing that only requires
    `{ read write getattr map }` and intentionally omits `open`). Do not suggest macros that
    over-grant access.
*   **Custom Macros:** No new custom M4 macro should be added unless highly compelling. Macros hide
    the effective access being granted.
*   **Explicit Arguments:** When defining a macro, only accept the *complete* type as an argument.
    Do not use partial string manipulation (e.g., `hal_attribute(foo)` expanding to `hal_foo`), as
    it breaks code searchability.
