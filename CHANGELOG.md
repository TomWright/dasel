# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Comments are kept when reading and writing YAML, TOML, HCL, INI, KDL and XML, including when converting between them ([#178](https://github.com/TomWright/dasel/issues/178)). Each value keeps the comments on the lines before it, at the end of its line and on the lines after it, so they stay with the value when it is changed, moved or sorted. Comments at the top and bottom of a file stay there. Compact output has no comments, except in XML, which already kept them.
- `--strip-comments` leaves comments out of the output, in every format including XML. It only changes what is written, so queries see the same data with or without it. In Go it is `parsing.WriterOptions.StripComments`.

### Changed

- The TOML writer keeps the order of keys in nested tables rather than sorting them.
- XML comments are now kept on the shared `comments` metadata rather than `xml_comments`. They are written with a space inside the markers, e.g. `<!-- note -->`, and `--` in a comment is written as `- -` rather than failing. An element holding only text, or nothing at all, is now read as a string even when a comment comes before it, where it used to be read as a map holding `#text`, or as an empty map. An element with a comment inside it is still read as a map, with the comment kept on `#text`, or after the element if it has no text.
- Upgrade go-yaml from rc.7 to [v4.0.0](https://pkg.go.dev/go.yaml.in/yaml/v4@v4.0.0), the first stable v4 release.
- Updated `gopkg.in/ini.v1` to v1.68.0, `github.com/zclconf/go-cty` to v1.20.0 and `github.com/alecthomas/kong` to v1.17.0.

### Fixed

- TOML multi-line strings inside tables keep their `"""` form when written back out, as they already did at the top level. They used to be written on one line with `\n`.
- TOML inline tables inside tables, such as `type = { edible = false }` under `[product]`, stay inline when written back out, as they already did at the top level. They used to be written as a table of their own, `[product.type]`.
- KDL `--compact` output separates top-level nodes with `;`. They used to be written with nothing between them, e.g. `a 1b 2`, which reads back as a single node.
- The KDL writer quotes names that aren't valid bare identifiers in the version written, such as `#text`, `-5` or, in version 2, `a#b`. They were written bare and read back as other names or as numbers. Control characters in strings, and the characters version 2 doesn't allow in a document, are now written as escapes like `\u{1}`, which both versions read.
- The XML declaration and other processing instructions before a root element holding only text, e.g. `<?xml version="1.0"?>` followed by `<r>text</r>`, are kept when writing XML. They used to be dropped. An XML declaration further into the document, which the reader accepts, is left out, as XML only allows one at the start.
- YAML sequences and mappings written in flow style (`[a, b]`, `{a: 1}`) keep that style when written back out, including when a query edits a different field. They used to be rewritten in block style. Selecting a flow sequence or mapping on its own (e.g. `dasel -i yaml 'key1'`) now prints it in flow style too ([#278](https://github.com/TomWright/dasel/issues/278)).
- The INI writer quotes a value ending in a backslash, e.g. `path = "C:\"`. Unquoted, the backslash carries the value on to the next line, so it was read back without the backslash and with the next line added to it.
- The INI reader no longer cuts a quoted value at a `;` or `#` inside the quotes. `a = "x ; y"` was read as `"x`, keeping the opening quote and dropping the rest; it is now read as `x ; y`. This comes from the `gopkg.in/ini.v1` update.
- The readers trim a leading UTF-8 byte order mark, which some tools write at the start of a document. JSON and TOML rejected it, and CSV kept it in the first header name, so a CSV document with a BOM written back out had the mark in its header; the output no longer contains it. A byte order mark inside the document is data and is left alone.
- `len` and `indexOf` count characters in a string rather than bytes, the same as string ranges and `reverse`. A non-ASCII string gave numbers that were too big, e.g. `len("日本語")` returned `9`, so `$this[0:len($this)-1]` failed with `slice index out of range`, and `$this[indexOf($this, "@")+1:]` on `"josé@example.com"` returned `"xample.com"` ([#596](https://github.com/TomWright/dasel/issues/596)).

## [v3.12.0] - 2026-12-09

### Added

- New `plain` output format for writing a scalar as an unquoted string, e.g. `dasel -i json -o plain 'name'` prints `world` rather than `"world"`. Maps and slices have no plain representation and are rejected with an error. Output only - there is no `plain` reader, since plain text carries no structure. Multi-document input writes one value per line.

### Changed

- Updated `github.com/pelletier/go-toml/v2` to v2.4.3, which includes the fixes from [GHSA-frc4-6h9q-39fq](https://github.com/pelletier/go-toml/security/advisories/GHSA-frc4-6h9q-39fq) ([#550](https://github.com/TomWright/dasel/issues/550)).
- Upgrade go-yaml from rc.3 to [rc.7](https://pkg.go.dev/go.yaml.in/yaml/v4@v4.0.0-rc.7).
- Updated `github.com/goccy/go-json` from v0.10.6 to v0.12.0. Truncated literals such as `nul` or `tru` are rejected rather than read as `null` and `true`, and the JSON writer escapes backspace and form feed as `\b` and `\f` rather than `\u0008` and `\u000c`.
- Checking whether a value is a string, int, float, bool, map or slice no longer allocates a new value, which cuts allocations when reading, writing and querying documents.

### Fixed

- Selectors containing non-ASCII characters are tokenized correctly. String literals such as `"Ägir"` were read byte by byte, so they came out garbled or failed with `unexpected EOF`, and anything after them was cut short, e.g. `filter(name == "Ägir")` returned `[]`. Non-ASCII property names such as `名前` also work now.
- Slicing a string with a range outside its bounds returns a `slice index out of range` error instead of panicking, e.g. `$this[3:10]` on `"hello"` or `$this[0:0]` on an empty string. This matches slicing an array, and also stops `reverse("")` from panicking.
- The TOML writer no longer drops or renames top-level keys that need quoting. Keys such as `-`, `a,b`, `q"x` and the empty key were skipped, truncated at the comma, cut at the quote or renamed to `F<n>`, e.g. `{"-":1,"a,b":2}` was written as `a = 2`.
- The JSON writer no longer escapes `<`, `>` and `&` as `\u003c`, `\u003e` and `\u0026`. That escaping is only needed when embedding JSON in HTML, so e.g. `dasel -i toml -o json` now emits `"setuptools>=77.0.3"` rather than `"setuptools\u003e=77.0.3"` ([#552](https://github.com/TomWright/dasel/issues/552)). The previous behaviour can be restored with the `json-escape=html` write flag.
- The YAML reader now reads `True`/`TRUE`/`False`/`FALSE` as booleans of the right value (they were all read as `false`) and accepts the YAML spellings of infinity and NaN (`.inf`, `-.inf`, `.nan` and their capitalised forms), which used to fail with a `strconv.ParseFloat` error. The YAML writer now writes infinity and NaN as `.inf`, `-.inf` and `.nan` instead of `!!float +Inf`, which other YAML tools can't read as a float. Files written by older versions of dasel (`!!float +Inf`, `!!float -Inf`, `!!float NaN`) are still read, as the reader falls back to `strconv.ParseFloat` when a `!!float` value isn't in core schema form. Values explicitly tagged `!!bool` may also use the YAML 1.1 spellings `yes`/`no`/`on`/`off` in any case; other non-boolean `!!bool` values (e.g. `!!bool maybe`) are now reported as an error instead of being read as `false`.
- The TOML writer no longer relies on go-toml encoding a bare value as a document root, which go-toml v2.4 rejects. Selecting a scalar or list and writing it as TOML (e.g. `dasel -i json -o toml 'hello'`) works again.
- Integer division and modulo by zero return an `integer division by zero` error instead of panicking, e.g. `1 / 0` or `5 % 0`. Float division is unchanged.
- Writing a list of tables as the top level value now emits a valid inline array of tables (e.g. `[{a = 1}, {a = 2}]`) instead of table headers with an empty key.
- The JSON reader accepts numbers written in exponent notation without a fraction, e.g. `1e3` or `1E-2`. These are valid JSON but the reader only treated a number as a float when it contained a `.`, so it tried to parse the exponent form as an integer and failed with `strconv.ParseInt: invalid syntax`.
- The XML writer writes int, float and bool values as child elements. It only accepted strings, so converting e.g. `{"a":{"b":1}}` to XML failed with `xml writer does not support value type: int`. Floats use the same formatting as attributes, and `null` values are still rejected.
- The JSON writer escapes map keys. Keys were written as-is between quotes, so a key containing `"`, `\` or a control character produced invalid JSON, e.g. `{"a\"b": 1}` was written as `{"a"b": 1}`.
- A multi-byte `csv-delimiter` is decoded as a rune rather than a byte. `--rw-flag csv-delimiter=§` used to take the first byte of the encoding, so nothing split on read and the write side emitted a mangled separator. A delimiter that isn't exactly one character is now rejected instead of silently truncated.
- Comparing two maps that have the same number of keys but different key names returns `false` instead of failing with `map key not found`, e.g. `{"a":1} == {"b":1}`.
- The CSV writer handles rows with different keys. The header is now every key across all rows, and a missing key is an empty cell. A key absent from the first row used to be dropped silently, and a key absent from a later row was an error.
- TOML dates, times and datetimes stay unquoted when a TOML file is written back. They were read as plain strings, so any TOML to TOML edit wrote e.g. `date = 2024-03-01T10:00:00Z` as `date = '2024-03-01T10:00:00Z'`, which other TOML readers then load as a string.
- The JSON reader rejects unmatched closing delimiters at the document root, e.g. `]` or `{"a":1}]`. These used to be accepted silently, discarding any input after them.
- The YAML reader resolves merge keys (`<<`) again, as it did in v2. `bar: {<<: *foo, two: 2}` used to be read as a map with a literal `<<` key holding a copy of `foo`, so `bar.one` was not found and the `<<` key leaked into JSON and other outputs. Merged keys now become keys of the map. Explicit keys take precedence over merged keys and, for `<<: [*a, *b]`, keys from earlier maps take precedence over later ones, as in the [YAML merge key spec](https://yaml.org/type/merge.html). A merge value that isn't a map or a sequence of maps is rejected with `ErrYamlInvalidMergeValue`. A second `<<` key in the same mapping is rejected with `ErrYamlDuplicateMergeKey`, as go-yaml does; merging several maps is written `<<: [*a, *b]`. Writing YAML still expands merges and aliases ([#285](https://github.com/TomWright/dasel/issues/285)).
- The JSON reader rejects missing, extra and misplaced commas and colons inside objects and arrays, e.g. `[1 2]`, `[1,]`, `{"a" 1}` or `{"a":1,"b"}`. These used to be read without an error, and could drop a key (`{"a"}` was read as `{}`) or pair a key with the wrong value (`{"a":1 "b" "c"}` was read as `{"a":1,"b":"c"}`) ([#575](https://github.com/TomWright/dasel/issues/575)).
- The TOML reader returns an error for invalid TOML instead of an empty or partial document. The parser stopped at a syntax error but the error was never checked, so input such as `a = 0xg` or an unclosed `[table` was read as `{}`, or as whatever came before the error, with exit code 0. Errors include the line and column, e.g. `line 3, column 5: unexpected character U+003D '=' at start of value`.
- The TOML reader accepts `+nan` and `-nan`. They are valid TOML floats but were passed to `strconv.ParseFloat`, which only accepts an unsigned `nan`, so reading them failed with `invalid syntax`.
- The HCL reader keeps attributes in the order they appear in the input. hclsyntax stores them in a map, so they came out in a different order on each run, which also made converted output differ from run to run.
- The HCL reader returns an error for invalid HCL instead of a partial document. Parse errors from hclsyntax were ignored, so e.g. `a = 1 b = 2` was read as `{"a": 1}` and an unclosed block was read up to the point it broke off, with exit code 0. Errors include the position, e.g. `input:1,7-8: Missing newline after argument`. This also applies to HCL1 syntax that HCL2 does not accept, such as quoted argument names or setting the same argument twice, which used to be partly read.
- The HCL writer returns an error for NaN and infinity, which HCL has no way to represent, e.g. `hcl cannot represent NaN`. Writing NaN used to panic with `Float.SetFloat64(NaN)`, and infinity was written as `+Inf` or `-Inf`, which isn't valid HCL and can't be read back as a number.
- The YAML writer writes floats with no fractional part with a decimal point, e.g. `1.0`, so they are read back as floats. go-yaml rc.7 drops the `!!float` tag that v3.11.2 wrote (`!!float 1`), so they came out as `1` and turned into integers, e.g. `version: 1.0` was rewritten as `version: 1`, and JSON `{"v": 1.0}` converted to YAML and then TOML gave `v = 1`.

### Security

- Fixed stack overflow (unrecoverable `fatal error`) in the KDL reader when parsing deeply nested children blocks ([GHSA-v72w-jh9m-fv4r](https://github.com/TomWright/dasel/security/advisories/GHSA-v72w-jh9m-fv4r)). The KDL parser is mutually recursive over children blocks (`parseDocument` -> `parseNode` -> `parseNodeEntries` -> `parseDocument`) and was missed when the JSON and XML readers gained depth caps. It now enforces the same 10,000-level nesting limit and returns a clean error (`ErrKDLMaxDepthExceeded`) instead of crashing the process. Both recursion sites are covered, including the slashdashed (`/-{ }`) children block.
- Fixed stack overflow (unrecoverable `fatal error`) in the selector parser when parsing deeply nested selectors, e.g. hundreds of thousands of nested `(` ([GHSA-x8h3-f384-w6mq](https://github.com/TomWright/dasel/security/advisories/GHSA-x8h3-f384-w6mq)). Groups, arrays, objects, function arguments and unary operators all recurse through `parseExpression` with no limit. This was reachable with untrusted data as well as untrusted selectors, because the `dasel` reader (`-i dasel`) parses its input as a selector. The parser now enforces the same 10,000-level nesting limit as the JSON, XML and KDL readers and returns a clean error (`parser.ErrMaxDepthExceeded`) instead of crashing the process.
- Fixed stack overflow (unrecoverable `fatal error`) in the HCL reader when parsing deeply nested input ([GHSA-vp9c-vg9c-6jjg](https://github.com/TomWright/dasel/security/advisories/GHSA-vp9c-vg9c-6jjg)). The overflow happened inside `hclsyntax.ParseConfig`, which has no depth limit of its own, so the reader now checks nesting depth from the lexer's tokens before parsing and returns a clean error (`ErrHCLMaxDepthExceeded`) past the same 10,000-level limit as the other readers. Blocks, tuples, objects, parentheses, function calls, string templates and `%{ if }`/`%{ for }` directives are covered, as well as chains of unary operators and conditionals, which recurse without any brackets.
- Fixed panic (index out of range) when a range selector was applied to a string with bounds outside the string, e.g. `name[1:]` on an empty string or `msg[100:]` on a short one ([GHSA-rm38-3m5q-grhj](https://github.com/TomWright/dasel/security/advisories/GHSA-rm38-3m5q-grhj), [#580](https://github.com/TomWright/dasel/pull/580)). The selector didn't need to be untrusted - an ordinary range selector crashed the process when the input data held a shorter string than expected. String ranges now return the same `SliceIndexOutOfRange` error as slice ranges.
- Fixed exponential time and memory use in the INI reader when section names nest, e.g. `[a]`, `[a.a]`, `[a.a.a]` ([GHSA-c539-8594-85c8](https://github.com/TomWright/dasel/security/advisories/GHSA-c539-8594-85c8)). The reader recursed over go-ini's `ChildSections`, which returns every descendant rather than just direct children, so each section was read once per ancestor and the work doubled with each level. A document of under 1KB could exhaust memory. Each section is now nested once, under its nearest parent section. This also removes the duplicate copies of deeper sections that used to appear under every ancestor, e.g. `[a.a.a]` is now only nested under `[a.a]`, not under both `[a]` and `[a.a]`.
- Fixed a panic (`index out of range`) in the JSON reader when an unterminated string contains a few hundred bytes of invalid UTF-8, e.g. `"` followed by 600 `0xff` bytes. The panic happened inside go-json v0.10.6 and crashed the process. go-json v0.12.0 returns an error instead.

## [v3.11.2] - 2026-06-27

### Security

- Fixed panic (index out of range) in the selector lexer when the input ends with whitespace, e.g. `dasel query 'a '` ([GHSA-65gg-g7rw-6cpc](https://github.com/TomWright/dasel/security/advisories/GHSA-65gg-g7rw-6cpc)). The whitespace-skip loop could advance the position to the end of input, after which the next character access had no bounds check.

## [v3.11.1] - 2026-06-20

### Security

- Fixed stack overflow (unrecoverable `fatal error`) in the JSON and XML readers when parsing deeply nested input ([GHSA-cqxr-jxr2-85pq](https://github.com/TomWright/dasel/security/advisories/GHSA-cqxr-jxr2-85pq)). Both readers now enforce a 10,000-level nesting depth limit and return a clean error (`ErrJSONMaxDepthExceeded` / `ErrXMLMaxDepthExceeded`) instead of crashing the process.

## [v3.11.0] - 2026-05-19

### Added

- Support for newline-delimited JSON (NDJSON) input. Multiple JSON values in a single input are now parsed as a multi-document branch, matching the existing YAML multi-document behaviour.

### Fixed

- Strip leading "v" from version output for consistency across build methods (Docker vs Homebrew).

## [v3.10.1] - 2026-05-13

### Fixed

- Fixed a non-terminating loop in the selector lexer when tokenizing unterminated regex patterns (e.g. `r/abc`). The tokenizer now returns an error instead of looping indefinitely.
- Fix panic when selector query contains a trailing backslash in a quoted string ([GHSA-m5j3-4634-c2vq](https://github.com/TomWright/dasel/security/advisories/GHSA-m5j3-4634-c2vq)).

## [v3.10.0] - 2026-05-13

### Added

- KDL format support (`-i kdl` / `-o kdl`) for reading and writing [KDL](https://kdl.dev/) configuration files (#504). Supports both v1 and v2 syntax with automatic version detection. Output version is configurable via `--write-flag kdl-version=1` or `--write-flag kdl-version=2` (default).

## [v3.9.0] - 2026-05-13

### Added

- `groupBy(expr)` function to group array elements by a derived key expression, producing a map of key to matching elements.
- `reduce(expr, init, update)` function for folding arrays into a single value using an accumulator (`$acc`).
- `mapValues(expr)` function for transforming all values of a map/object while preserving keys.
- `$key` variable available in all iteration expressions (`filter`, `map`, `each`, `sortBy`, `groupBy`, `any`, `all`, `count`, `reduce`, `mapValues`, `search`, recursive descent). Provides the current index (for slices) or key name (for maps).

## [v3.8.1] - 2026-04-30

- `dasel man` now generates a reproducible manpage based on [SOURCE_DATE_EPOCH](https://reproducible-builds.org/specs/source-date-epoch).

## [v3.8.0] - 2026-04-26

### Added

- `dasel completion <shell>` subcommand to generate shell completion scripts for bash, zsh, fish, and powershell (#497).
- `dasel man` subcommand to generate a man page (#497).

### Fixed

- YAML string quote style (double, single, literal, folded) is now preserved on round-trip (#452).

## [v3.7.0] - 2026-04-25

### Changed

- `merge` function now performs deep merge, recursively merging nested maps (#133).

## [v3.6.0] - 2026-04-25

### Added

- `--compact` flag for compact output (no indentation/newlines).

### Changed

- `stringify` function now produces compact output.

### Fixed

- Compact/pretty output support for JSON, TOML, YAML, and XML writers (#457).

## [v3.5.0] - 2026-04-25

### Added

- `split` function that splits a string by a separator into an array of strings.
- `toLower` function that converts a string to lowercase.
- `toUpper` function that converts a string to uppercase.
- `trim` function that trims whitespace from both ends of a string.
- `trimPrefix` function that trims a prefix from a string.
- `trimSuffix` function that trims a suffix from a string.
- `startsWith` function that checks if a string starts with a given prefix.
- `endsWith` function that checks if a string ends with a given suffix.
- `indexOf` function that returns the index of the first occurrence of a substring, or -1 if not found.
- `abs` function that returns the absolute value of a number.
- `floor` function that returns the largest integer less than or equal to the input.
- `ceil` function that returns the smallest integer greater than or equal to the input.
- `round` function that rounds a number to the nearest integer.
- `avg` function that returns the average of the given numbers.
- `flatten` function that flattens a nested array by one level.
- `unique` function that removes duplicate values from an array.
- `first` function that returns the first element of an array.
- `last` function that returns the last element of an array.
- `values` function that returns the values of a map as an array.
- `entries` function that converts a map into an array of `{key, value}` objects.
- `fromEntries` function that converts an array of `{key, value}` objects into a map.
- `toBool` function that converts a value to a boolean.
- `any` expression that returns true if any element in an array matches the predicate.
- `all` expression that returns true if all elements in an array match the predicate.
- `count` expression that counts the number of elements in an array that match the predicate.
- `stringify` function that serializes a structured value into a format string (inverse of `parse`).
- Ternary operator (`condition ? then : else`).

### Fixed

- Fixed a bug in YAML and TOML parsers that caused them to fail when parsing non-base10 numbers (e.g. hex, binary, octal).
- Fixed a bug in the `toInt` function that caused it to fail when parsing non-base10 numbers (e.g. hex, binary, octal).
- XML child element ordering now has more comprehensive round-trip handling. Thanks @takeokunn.
- XML writer now validates element and attribute names per the XML 1.0 spec, returning a clear error for invalid names instead of producing malformed XML. Thanks @lawrence3699.

## [v3.4.1] - 2026-03-30

### Fixed

- Escape characters in query strings now work as expected, e.g. `\n` will be treated as a newline character instead of the literal string `\n`.
- Fixed a typo in the `<=` token that could cause a display issue.

## [v3.4.0] - 2026-03-19

### Added

- `keys` func that returns the keys or indices of a node. [See docs](https://daseldocs.tomwright.me/functions/keys).

## [v3.3.2] - 2026-03-18

### Fixed
- Fixed a bug that caused the `get` function to return `false` instead of an error when doing an invalid lookup.
- Fixed an issue with reading/writing null values in YAML.
- Fixed a nil pointer dereference when reading/writing null YAML documents.
- Fixed a security issue allowing unbounded YAML expansion. Thanks to @kq5y.

## [v3.3.1] - 2026-02-26

### Fixed

- Fixed query selector parsing issue that incorrectly parsed array accessors when they followed a `filter` or `map` call.

## [v3.3.0] - 2026-02-25

### Added
- `replace` function to replace occurrences of a substring in a string with another string. [See docs](https://daseldocs.tomwright.me/functions/replace).

## [v3.2.3] - 2026-02-23

### Added
- XML parser now preserves comments and processing instructions during round-trip (#175).

### Fixed
- Spread operator within array construction is now honoured.

## [v3.2.2] - 2026-02-13

### Changed
- Swapped to use goccy/go-json for improved performance. Thanks @imix
- Updated model `IsScalar` internals to improve efficiency. Thanks @imix
- General dependency updates.

### Fixed
- TOML parser sub table parsing. Thanks @pmeier

## [v3.2.1] - 2026-01-05

### Fixed
- XML parser now correctly handles empty CDATA.

## [v3.2.0] - 2025-12-26

### Added
- `join` function to join array elements into a single string with a specified separator. [See docs](https://daseldocs.tomwright.me/functions/join).

## [v3.1.4] - 2025-12-18

### Fixed
- `Select` func in the exposed go API now correctly maps return values to the respective types.

## [v3.1.3] - 2025-12-18

### Fixed
- XML documents no longer create redundant `root` or `item` elements.
- Dasel no longer loses value metadata when reading/writing to internal models.

## [v3.1.2] - 2025-12-17

### Fixed

- Fix XML reading/writing when XML processing instructions are present.

## [v3.1.1] - 2025-12-16

### Fixed

- Homebrew release.

## [v3.1.0] - 2025-12-16

### Added
- `sum` function to sum numeric values in an array. [See docs](https://daseldocs.tomwright.me/functions/sum).

## [v3.0.0] - 2025-12-15

### Added
- Major new version release.
- INI support.
- HCL support.
- Dasel syntax now supports variables and expressions.
- Files can now be read and parsed inside a dasel query.
- Variables can now be passed to dasel from the command line.
- Support for comments in queries.
- Dasel config file to define default file format.
- Interactive mode for dasel CLI (alpha).

### Changed
- Go module path changed to `github.com/tomwright/dasel/v3`.
- Internal changes to support new version.
- Query/selector syntax revamp. See [docs](https://daseldocs.tomwright.me) for more information.
- Majority of read/write operations will now maintain ordering.
- Migrated from Cobra to Kong for CLI parsing/processing.
- Removed `put` and `delete` commands. Instead, modify within the query and use `--root` flag.

### Fixed
- File redirect now works in the same way as piped input.
- Various other bug fixes and improvements.
- Whitespace in query syntax is now handled correctly.

## [v2.8.1] - 2024-06-30

### Fixed
- Fixed a bug related to yaml aliases.

## [v2.8.0] - 2024-06-28

### Fixed

- Fixed a bug that could cause a panic.
- `type()` now returns `null` instead of `unknown` for null values.
- Added YAML support for merge tag/aliases. Thanks to [pmeier](https://github.com/pmeier). [Issue 285](https://github.com/TomWright/dasel/issues/285).

## [v2.7.0] - 2024-03-14

### Added

- `null()` function. [See docs](https://daseldocs.tomwright.me/functions/null)

### Fixed

- Dasel now correctly handles `null` values.

## [v2.6.0] - 2024-02-15

### Added

- Support for `--indent` flag.
- More descriptive errors when dasel fails to open a file.

### Changed

- Docker build improvements in workflows.

## [v2.5.0] - 2023-11-28

### Added

- Add `man` that generates manpages for all dasel subcommands.

### Fixed

- Fixed an issue when [parsing empty input documents](https://github.com/TomWright/dasel/issues/374).

## [v2.4.1] - 2023-10-18

### Fixed

- JSON output now acts as expected regarding the EscapeHTML flag.

## [v2.4.0] - 2023-10-18

### Added

- `orDefault()` function. [See docs](https://daseldocs.tomwright.me/functions/ordefault)
- `--csv-comma` flag to change the csv separator.
- `--csv-write-comma` flag to change the csv separator specifically for writes.
- `--csv-comment` flag to change the csv comment character.
- `--csv-crlf` flag to enable or disable CRLF output when working with csv files.

### Fixed

- Resolved an issue with YAML parser that was causing strings to be read as booleans.
- Fix a parsing issue with CSV types that forced you to expand and merge in order for it selects to work [Issue 364](https://github.com/TomWright/dasel/issues/364).

## [v2.3.6] - 2023-08-30

### Fixed

- XML is now formatted correctly. (https://github.com/TomWright/dasel/issues/354)

## [v2.3.5] - 2023-08-29

### Changed

- Small internal optimisation (https://github.com/TomWright/dasel/pull/341)
- Update to go 1.21
- Upgrade dependencies

### Fixed

- Resolved an issue with YAML parser that was causing strings to be read as numbers.
- Timestamps can now be resolved as expected in YAML.

## [v2.3.4] - 2023-06-01

### Fixed

- `len` function now works with new map type.
- `keys` function now works with new map type.

## [v2.3.3] - 2023-05-31

### Fixed

- Errors when selecting data are now correctly handled.

## [v2.3.2] - 2023-05-31

### Fixed

- Restored previous octal, binary and hex number parsing support in YAML and `put` command.

## [v2.3.1] - 2023-05-29

### Fixed

- `version` command now outputs correct version information (only affected v2 onwards)

## [v2.3.0] - 2023-05-29

### Changed

- Maps are now ordered internally.
- JSON and YAML maps maintain ordering on read/write.
- `all()` func now works with strings.
- `index()` func now works with strings.

### Fixed

- Multi-document output should now be displayed correctly.
- Index shorthand selector now works with multiple indexes.
- Null values are now correctly handled.

## [v2.2.0] - 2023-04-17

### Added

- `keys()` function.

## [v2.1.2] - 2023-03-27

### Added

- Join function.
- String function.

### Fixed

- Null error caused by null values in arrays. See [PR 307](https://github.com/TomWright/dasel/pull/307).

## [v2.1.1] - 2023-01-19

### Fixed

- Changed go module to `github.com/tomwright/dasel/v3` to ensure it works correctly with go modules.

## [v2.1.0] - 2023-01-11

### Added

- Ability to jump to a parent x levels up with `parent(x)`. Defaults to 1 level.

## [v2.0.2] - 2022-12-07

### Fixed

- Argument parsing issue that caused files to be written to the wrong place. See [discussion 268](https://github.com/TomWright/dasel/discussions/268).

## [v2.0.1] - 2022-12-07

### Added

- `float` type in `put` command.

### Fixed

- Output values are now correctly de-referenced. This fixed issues with encoded values not appearing correctly.
- Escape characters in selector strings now work as expected.

## [v2.0.0] - 2022-12-02

See [documentation](https://daseldocs.tomwright.me) for all changes.

- Selector syntax

## [v1.27.3] - 2022-10-18

### Fixed

- The compact flag now works with the XML parser.

## [v1.27.2] - 2022-10-18

### Fixed

- Help text for select and delete commands now contain all available parsers.
- Errors now implement the `Is` interface so they are easier to use from go.
- Floats are now formatted in decimal format instead of scientific notification when writing to CSV ([Issue 245](https://github.com/TomWright/dasel/issues/245), [Issue 229](https://github.com/TomWright/dasel/issues/229))

## [v1.27.1] - 2022-09-28

### Fixed

- Improved selector comparison parsing to allow matching on values containing special characters.

## [v1.27.0] - 2022-09-26

### Added

- New `value-file` flag allows you to `put` values read from a file ([Issue 246](https://github.com/TomWright/dasel/issues/246))

## [v1.26.1] - 2022-08-24

### Fixed

- Make the completion command available for use ([Issue 216](https://github.com/TomWright/dasel/issues/216))
- Make the `__complete` command available for use

## [v1.26.0] - 2022-07-09

### Added

- Search optional selector - `(#:key=value)`

## [v1.25.1] - 2022-06-29

### Added

- Pre-commit hooks for validate command.

## [v1.25.0] - 2022-06-26

### Added

- Support for struct type usage in go package.
- Validate command.

## [v1.24.3] - 2022-04-23

### Added

- Gzip compressed binaries on releases.

## [v1.24.2] - 2022-04-22

### Fixed

- Update a package to avoid a High Vulnerability in golang.org/x/crypto with CVE ID [CVE-2022-27191](https://github.com/advisories/GHSA-8c26-wmh5-6g9v)

## [v1.24.1] - 2022-03-28

### Changed

- `storage` package has been moved outside the `internal` package.

### Fixed

- New funcs added in `v1.24.0` can now be used as expected since you can now access the `storage.ReadWriteOption`.

## [v1.24.0] - 2022-03-18

### Added

- `Node.NewFromFile` func to load a root node from a file.
- `Node.NewFromReader` func to load a root node from an `io.Reader`.
- `Node.WriteToFile` func to write results to a file.
- `Node.Write` func to write results to an `io.Writer`.

## [v1.23.0] - 2022-03-10

### Fixed

- Update github.com/pelletier/go-toml to consume fix for https://github.com/TomWright/dasel/issues/191.

### Added

- Sprig functions to output formatter template.

## [v1.22.1] - 2021-11-09

### Fixed

- Cleaned up error output

## [v1.22.0] - 2021-11-09

### Added

- Type selector `[@]`.

### Fixed

- Errors are now written to stderr as expected.

## [v1.21.2] - 2021-10-21

### Added

- Linux arm32 build target.

## [v1.21.1] - 2021-09-30

### Changed
- `--escape-html` flag now defaults to false.

## [v1.21.0] - 2021-09-29

### Added
- `--escape-html` flag.

### Fixed
- `put document` and `put object` are now aware of the `--merge-input-documents` flag.

## [v1.20.1] - 2021-09-28

### Added

- `buster-slim` and `alpine` tags to built docker images.

### Fixed

- Different encodings in XML files are now [handled as expected](https://github.com/TomWright/dasel/issues/164).

## [v1.20.0] - 2021-08-30

### Added

- `-v`, `--value` flag to workaround [dash issue](https://github.com/TomWright/dasel/issues/117).

### Fixed

- Fixed an issue in which unicode characters could cause issues when parsing selectors.

## [v1.19.0] - 2021-08-14

### Added

- `--colour`,`--color` flag to enable colourised output in select command.

## [v1.18.0] - 2021-08-11

### Added

- `--format` flag to `select` command.

## [v1.17.0] - 2021-08-08

### Added

- Support for `!=` comparison operator in dynamic and search selectors.
- Support for `-`/`keyValue` key in dynamic selectors.

## [v1.16.1] - 2021-08-02

### Fixed

- Fixed a bug that stopped the delete command editing files in place.

## [v1.16.0] - 2021-08-01

### Added

- Delete command.

## [v1.15.0] - 2021-05-06

### Added

- `--merge-input-documents` flag.

### Changed

- Optional `noupdater` build tag to disable the self-update command.

### Fixed

- Empty XML documents are now parsed correctly.
  - https://github.com/TomWright/dasel/issues/131

## [v1.14.1] - 2021-04-15

### Added

- arm64 build support.

## [v1.14.0] - 2021-04-11

### Added

- `.[#]` length selector.
- `>` comparison operator.
- `>=` comparison operator.
- `<` comparison operator.
- `<=` comparison operator.

## [v1.13.6] - 2021-03-29

### Changed

- Development versions of dasel will now include more specific version information where possible.

### Fixed

- Fix an issue that stopped dasel being able to output CSV documents when parsed from JSON.

## [v1.13.5] - 2021-03-22

### Fixed

- Empty map values are now initialised as `map[string]interface{}` rather than `map[interface{}]interface{}`.

## [v1.13.4] - 2021-03-11

### Fixed

- Empty document input is now treated different in select and put commands.
  - https://github.com/TomWright/dasel/issues/99
  - https://github.com/TomWright/dasel/issues/102

## [v1.13.3] - 2021-03-05

### Fixed

- Blank YAML and CSV input is now treated as an empty document.

### Changed

- Blank JSON input is now treated as an empty document.

## [v1.13.2] - 2021-02-25

### Changed

- Improved information provided in `UnsupportedTypeForSelector` errors.
- Upgrade to go 1.16.

### Fixed

- Make sure the `-n`,`--null` flag has an effect in multi-select queries.

## [v1.13.1] - 2021-02-18

### Fixed

- Added `CGO_ENABLED=0` build flag to ensure linux_amd64 builds are statically linked.

## [v1.13.0] - 2021-02-11

### Added

- `--length` flag to select command.

## [v1.12.2] - 2021-01-05

### Fixed

- Fix a bug that stopped the write parser being properly detected when writing to the input file.

## [v1.12.1] - 2021-01-05

### Changed

- Build workflows now updated to run on ubuntu-latest and use a matrix to build assets for `linux`, `darwin` and
  `windows` for both `amd64` and `386`.

### Fixed

- Release asset for macos/darwin is now named `dasel_darwin_amd64` instead of `dasel_macos_amd64`.
- Self-updater now identifies `dev` version as development.

## [v1.12.0] - 2021-01-02

### Added

- Add `-c`, `--compact` flag to remove pretty-print formatting from JSON output.
- Defined `storage.IndentOption(indent string) ReadWriteOption`.
- Defined `storage.PrettyPrintOption(enabled bool) ReadWriteOption`.

### Changed

- Changed `storage.Parser` funcs to allow the passing of `...ReadWriteOption`.

## [v1.11.0] - 2020-12-22

### Added

- Benchmark info now contains graphs.
- `update` command to self-update dasel.

### Changed

- Benchmark info now directly compares dasel, jq and yq.

## [v1.10.0] - 2020-12-19

### Added

- Add `dasel put document` command.
- Benchmark information.

### Fixed

- `-r`,`--read` and `-w`,`--write` flags are now used in `dasel put object`.
- Fix issues that occurred when writing to the root node.

### Changed

- Command names and descriptions.

## [v1.9.1] - 2020-12-12

### Fixed

- Stopped parsing XML entities in strings.

## [v1.9.0] - 2020-12-12

### Added

- Add keys/index selector in multi queries.
- Add `-n`,`--null` flag.

## [v1.8.0] - 2020-12-01

### Added

- Add ability to use `ANY_INDEX` (`[*]`) and `DYNAMIC` (`(x=y)`) selectors on maps/objects.

## [v1.7.0] - 2020-11-30

### Added

- Add `-r`,`--read` and `-w`,`--write` flags to specifically choose input/output parsers. This allows you to convert data between formats.

## [v1.6.2] - 2020-11-18

### Added

- Add support for multi-document JSON files.

## [v1.6.1] - 2020-11-17

### Changed

- Remove some validation on `dasel put object` to allow you to put empty objects.

## [v1.6.0] - 2020-11-17

### Added

- Add search selector to allow recursive searching from the current node.

## [v1.5.1] - 2020-11-14

### Fixed

- Fixed an issue that stopped new values being saved.

## [v1.5.0] - 2020-11-12

### Added

- Add ability to use `\` as an escape character in selectors.

## [v1.4.1] - 2020-11-11

### Fixed

- Fix an issue when parsing dynamic selectors.

## [v1.4.0] - 2020-11-08

### Added

- Add `-m`,`--multiple` flag to deal with multi-value queries.
- Add `ANY_INDEX` or `[*]` selector.
- Add `NextMultiple` property to the `Node` struct - this is used when processing multi-value queries.
- Add `Node.QueryMultiple` func.
- Add `Node.PutMultiple` func.

## [v1.3.0] - 2020-11-08

### Added

- Add support for CSV files.

## [v1.2.0] - 2020-11-07

### Added

- Add support for multi-document YAML files.
- Add CodeQL step in github actions.

### Changed

- Docker image is now pushed to ghcr instead of github packages.

## [v1.1.0] - 2020-11-01

### Added

- Add sub-selector support in dynamic selectors.

## [v1.0.4] - 2020-10-30

### Added

- Add `--plain` flag to tell dasel to output un-formatted values.

## [v1.0.3] - 2020-10-29

### Changed

- Command output is now followed by a newline.

## [v1.0.2] - 2020-10-28

### Added

- Docker image is now built and pushed when a new release is tagged.

## [v1.0.1] - 2020-10-28

### Added

- Add support for XML.

### Changed

- Add `-` as an alias for `stdin`/`stdout` in `--file` and `--output` flags.
- Selector can now be given as the first argument making the flag itself optional.
- `select` is now the default command.

## [v1.0.0] - 2020-10-27

### Added

- Add lots of tests.
- Add docs.
- Got accepted to go-awesome.

## [v0.0.5] - 2020-09-27

### Added

- Add support for TOML.

## [v0.0.4] - 2020-09-27

### Added

- Ability to check against the node value in a dynamic selector.
- Code coverage.

### Changed

- Use reflection instead of fixed type checks.

## [v0.0.3] - 2020-09-24

### Changed

- Use reflection instead of fixed type checks.
- Extract commands into their own functions to make them testable.

## [v0.0.2] - 2020-09-23

### Added

- Add ability to pipe data in/out of dasel.
- Add dasel put command.

## [v0.0.1] - 2020-09-22

### Added

- Everything!

[unreleased]: https://github.com/TomWright/dasel/compare/v3.12.0...HEAD
[v3.12.0]: https://github.com/TomWright/dasel/compare/v3.11.2...v3.12.0
[v3.11.2]: https://github.com/TomWright/dasel/compare/v3.11.1...v3.11.2
[v3.11.1]: https://github.com/TomWright/dasel/compare/v3.11.0...v3.11.1
[v3.11.0]: https://github.com/TomWright/dasel/compare/v3.10.1...v3.11.0
[v3.10.1]: https://github.com/TomWright/dasel/compare/v3.10.0...v3.10.1
[v3.10.0]: https://github.com/TomWright/dasel/compare/v3.9.0...v3.10.0
[v3.9.0]: https://github.com/TomWright/dasel/compare/v3.8.1...v3.9.0
[v3.8.1]: https://github.com/TomWright/dasel/compare/v3.8.0...v3.8.1
[v3.8.0]: https://github.com/TomWright/dasel/compare/v3.7.0...v3.8.0
[v3.7.0]: https://github.com/TomWright/dasel/compare/v3.6.0...v3.7.0
[v3.6.0]: https://github.com/TomWright/dasel/compare/v3.5.0...v3.6.0
[v3.5.0]: https://github.com/TomWright/dasel/compare/v3.4.1...v3.5.0
[v3.4.1]: https://github.com/TomWright/dasel/compare/v3.4.0...v3.4.1
[v3.4.0]: https://github.com/TomWright/dasel/compare/v3.3.2...v3.4.0
[v3.3.2]: https://github.com/TomWright/dasel/compare/v3.3.1...v3.3.2
[v3.3.1]: https://github.com/TomWright/dasel/compare/v3.3.0...v3.3.1
[v3.3.0]: https://github.com/TomWright/dasel/compare/v3.2.3...v3.3.0
[v3.2.3]: https://github.com/TomWright/dasel/compare/v3.2.2...v3.2.3
[v3.2.2]: https://github.com/TomWright/dasel/compare/v3.2.1...v3.2.2
[v3.2.1]: https://github.com/TomWright/dasel/compare/v3.2.0...v3.2.1
[v3.2.0]: https://github.com/TomWright/dasel/compare/v3.1.4...v3.2.0
[v3.1.4]: https://github.com/TomWright/dasel/compare/v3.1.3...v3.1.4
[v3.1.3]: https://github.com/TomWright/dasel/compare/v3.1.2...v3.1.3
[v3.1.2]: https://github.com/TomWright/dasel/compare/v3.1.1...v3.1.2
[v3.1.1]: https://github.com/TomWright/dasel/compare/v3.1.0...v3.1.1
[v3.1.0]: https://github.com/TomWright/dasel/compare/v3.0.0...v3.1.0
[v3.0.0]: https://github.com/TomWright/dasel/compare/v2.8.1...v3.0.0
[v2.8.1]: https://github.com/TomWright/dasel/compare/v2.8.0...v2.8.1
[v2.8.0]: https://github.com/TomWright/dasel/compare/v2.7.0...v2.8.0
[v2.7.0]: https://github.com/TomWright/dasel/compare/v2.6.0...v2.7.0
[v2.6.0]: https://github.com/TomWright/dasel/compare/v2.5.0...v2.6.0
[v2.5.0]: https://github.com/TomWright/dasel/compare/v2.4.1...v2.5.0
[v2.4.1]: https://github.com/TomWright/dasel/compare/v2.4.0...v2.4.1
[v2.4.0]: https://github.com/TomWright/dasel/compare/v2.3.6...v2.4.0
[v2.3.6]: https://github.com/TomWright/dasel/compare/v2.3.5...v2.3.6
[v2.3.5]: https://github.com/TomWright/dasel/compare/v2.3.4...v2.3.5
[v2.3.4]: https://github.com/TomWright/dasel/compare/v2.3.3...v2.3.4
[v2.3.3]: https://github.com/TomWright/dasel/compare/v2.3.2...v2.3.3
[v2.3.2]: https://github.com/TomWright/dasel/compare/v2.3.1...v2.3.2
[v2.3.1]: https://github.com/TomWright/dasel/compare/v2.3.0...v2.3.1
[v2.3.0]: https://github.com/TomWright/dasel/compare/v2.2.0...v2.3.0
[v2.2.0]: https://github.com/TomWright/dasel/compare/v2.1.2...v2.2.0
[v2.1.2]: https://github.com/TomWright/dasel/compare/v2.1.1...v2.1.2
[v2.1.1]: https://github.com/TomWright/dasel/compare/v2.1.0...v2.1.1
[v2.1.0]: https://github.com/TomWright/dasel/compare/v2.0.2...v2.1.0
[v2.0.2]: https://github.com/TomWright/dasel/compare/v2.0.1...v2.0.2
[v2.0.1]: https://github.com/TomWright/dasel/compare/v2.0.0...v2.0.1
[v2.0.0]: https://github.com/TomWright/dasel/compare/v1.27.3...v2.0.0
[v1.27.3]: https://github.com/TomWright/dasel/compare/v1.27.2...v1.27.3
[v1.27.2]: https://github.com/TomWright/dasel/compare/v1.27.1...v1.27.2
[v1.27.1]: https://github.com/TomWright/dasel/compare/v1.27.0...v1.27.1
[v1.27.0]: https://github.com/TomWright/dasel/compare/v1.26.1...v1.27.0
[v1.26.1]: https://github.com/TomWright/dasel/compare/v1.26.0...v1.26.1
[v1.26.0]: https://github.com/TomWright/dasel/compare/v1.25.1...v1.26.0
[v1.25.1]: https://github.com/TomWright/dasel/compare/v1.25.0...v1.25.1
[v1.25.0]: https://github.com/TomWright/dasel/compare/v1.24.3...v1.25.0
[v1.24.3]: https://github.com/TomWright/dasel/compare/v1.24.2...v1.24.3
[v1.24.2]: https://github.com/TomWright/dasel/compare/v1.24.1...v1.24.2
[v1.24.1]: https://github.com/TomWright/dasel/compare/v1.24.0...v1.24.1
[v1.24.0]: https://github.com/TomWright/dasel/compare/v1.23.0...v1.24.0
[v1.23.0]: https://github.com/TomWright/dasel/compare/v1.22.1...v1.23.0
[v1.22.1]: https://github.com/TomWright/dasel/compare/v1.22.0...v1.22.1
[v1.22.0]: https://github.com/TomWright/dasel/compare/v1.21.2...v1.22.0
[v1.21.2]: https://github.com/TomWright/dasel/compare/v1.21.1...v1.21.2
[v1.21.1]: https://github.com/TomWright/dasel/compare/v1.21.0...v1.21.1
[v1.21.0]: https://github.com/TomWright/dasel/compare/v1.20.1...v1.21.0
[v1.20.1]: https://github.com/TomWright/dasel/compare/v1.20.0...v1.20.1
[v1.20.0]: https://github.com/TomWright/dasel/compare/v1.19.0...v1.20.0
[v1.19.0]: https://github.com/TomWright/dasel/compare/v1.18.0...v1.19.0
[v1.18.0]: https://github.com/TomWright/dasel/compare/v1.17.0...v1.18.0
[v1.17.0]: https://github.com/TomWright/dasel/compare/v1.16.1...v1.17.0
[v1.16.1]: https://github.com/TomWright/dasel/compare/v1.16.0...v1.16.1
[v1.16.0]: https://github.com/TomWright/dasel/compare/v1.15.0...v1.16.0
[v1.15.0]: https://github.com/TomWright/dasel/compare/v1.14.1...v1.15.0
[v1.14.1]: https://github.com/TomWright/dasel/compare/v1.14.0...v1.14.1
[v1.14.0]: https://github.com/TomWright/dasel/compare/v1.13.6...v1.14.0
[v1.13.6]: https://github.com/TomWright/dasel/compare/v1.13.5...v1.13.6
[v1.13.5]: https://github.com/TomWright/dasel/compare/v1.13.4...v1.13.5
[v1.13.4]: https://github.com/TomWright/dasel/compare/v1.13.3...v1.13.4
[v1.13.3]: https://github.com/TomWright/dasel/compare/v1.13.2...v1.13.3
[v1.13.2]: https://github.com/TomWright/dasel/compare/v1.13.1...v1.13.2
[v1.13.1]: https://github.com/TomWright/dasel/compare/v1.13.0...v1.13.1
[v1.13.0]: https://github.com/TomWright/dasel/compare/v1.12.2...v1.13.0
[v1.12.2]: https://github.com/TomWright/dasel/compare/v1.12.1...v1.12.2
[v1.12.1]: https://github.com/TomWright/dasel/compare/v1.12.0...v1.12.1
[v1.12.0]: https://github.com/TomWright/dasel/compare/v1.11.0...v1.12.0
[v1.11.0]: https://github.com/TomWright/dasel/compare/v1.10.0...v1.11.0
[v1.10.0]: https://github.com/TomWright/dasel/compare/v1.9.1...v1.10.0
[v1.9.1]: https://github.com/TomWright/dasel/compare/v1.9.0...v1.9.1
[v1.9.0]: https://github.com/TomWright/dasel/compare/v1.8.0...v1.9.0
[v1.8.0]: https://github.com/TomWright/dasel/compare/v1.7.0...v1.8.0
[v1.7.0]: https://github.com/TomWright/dasel/compare/v1.6.2...v1.7.0
[v1.6.2]: https://github.com/TomWright/dasel/compare/v1.6.1...v1.6.2
[v1.6.1]: https://github.com/TomWright/dasel/compare/v1.6.0...v1.6.1
[v1.6.0]: https://github.com/TomWright/dasel/compare/v1.5.1...v1.6.0
[v1.5.1]: https://github.com/TomWright/dasel/compare/v1.5.0...v1.5.1
[v1.5.0]: https://github.com/TomWright/dasel/compare/v1.4.1...v1.5.0
[v1.4.1]: https://github.com/TomWright/dasel/compare/v1.4.0...v1.4.1
[v1.4.0]: https://github.com/TomWright/dasel/compare/v1.3.0...v1.4.0
[v1.3.0]: https://github.com/TomWright/dasel/compare/v1.2.0...v1.3.0
[v1.1.0]: https://github.com/TomWright/dasel/compare/v1.0.4...v1.1.0
[v1.0.4]: https://github.com/TomWright/dasel/compare/v1.0.3...v1.0.4
[v1.0.3]: https://github.com/TomWright/dasel/compare/v1.0.2...v1.0.3
[v1.0.2]: https://github.com/TomWright/dasel/compare/v1.0.1...v1.0.2
[v1.0.1]: https://github.com/TomWright/dasel/compare/v1.0.0...v1.0.1
[v1.0.0]: https://github.com/TomWright/dasel/compare/v0.0.5...v1.0.0
[v0.0.5]: https://github.com/TomWright/dasel/compare/v0.0.4...v0.0.5
[v0.0.4]: https://github.com/TomWright/dasel/compare/v0.0.3...v0.0.4
[v0.0.3]: https://github.com/TomWright/dasel/compare/v0.0.2...v0.0.3
[v0.0.2]: https://github.com/TomWright/dasel/compare/v0.0.1...v0.0.2
[v0.0.1]: https://github.com/TomWright/dasel/releases/tag/v0.0.1
