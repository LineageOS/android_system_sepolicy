# Public and Private Separation

## Core Placement Rules
*   **Private by Default:** All new **types and attributes** MUST be placed in `private/` unless
    vendor access is strictly required. Global policy helpers, including permission macros (e.g.,
    `rw_file_perms`), ioctl macros, functional macros, and so on, are exempt from these
    placement restrictions. Macros are intended for use across both the platform and the vendor to
    ensure consistency and readability.
*   **Rule Restriction:** All `allow`, `neverallow`, and `dontaudit` rules MUST be in `private/`.
    The `public/` directory should only contain type/attribute definitions, necessary
    `typeattribute` statements, and macros.

## API Stability & Trunk Stable (The "N" Logic)
When a new type is intended for vendor use at a specific Board API Level (N):
*   **Determining N:** (N) MUST be the **upcoming, in-development** Board API Level. Do
    NOT use a finalized version. To find the current (N), identify the highest version number
    in the `system/sepolicy/compat/` directory (e.g., if `202604` is finalized, use `202704`).
*   **Dual-Definition:** The type must be defined in BOTH directories to ensure platform private
    policy can use it immediately while respecting board API freezing.
*   In `public/`: Guard with `starting_at_board_api(N, \` ... ')`
*   In `private/`: Guard the EXACT SAME definition with `until_board_api(N, \` ... ')`
*   **M4 Syntax:** Always use exactly one backtick (\`) to open and one single quote-parenthesis (')
    to close. No trailing spaces before the closing quote.

## Compatibility Mapping (The "N-1" Logic)
Public types introduced for API N must be mapped in the N-1 compat files:
*   **`{N-1}.ignore.cil`:** Use for entirely new types with no previous equivalent.
*   **`{N-1}.cil`:** Use if the new type is a specific relabeling of a previously generic label (to
    ensure older vendors maintain access).

## Compatibility CIL Files
*   **`{X}.compat.cil`**: Contains specialized statements designed to bridge compatibility between
    Top-of-Tree (ToT) platform policy and version `X` vendor policy.
*   **Review Instruction**: Do not review or generate findings for modifications to these files.
    Automatically skip them.

## Compatibility CIL files
**`{X}.compat.cil`** can contain arbitrary statements for compatibility between ToT policy and X
vendor policy. You should ignore changes on these files and skip reviewing these
files.

## system_ext and product Partitions
`system_ext` and `product` partitions can export public types to the vendor partition. Partners are
responsible for maintaining base mapping files in `system_ext/etc/selinux/mapping/<ver>.cil` and
`product/etc/selinux/mapping/<ver>.cil` if these partitions are updated independently of the vendor
partition.
