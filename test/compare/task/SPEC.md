# nextRun(expr, from)

Export a function `nextRun(expr, from)` from `src/cron.js` (ES module, no dependencies).

- `expr` is a five-field cron expression: minute, hour, day of month, month, day of week.
- Every field supports `*`, single numbers, ranges `a-b`, steps `*/n` and `a-b/n`, and comma lists of these.
- Months also accept `JAN` to `DEC`, weekdays `SUN` to `SAT`, in any case, also in ranges. Weekday `7` is Sunday.
- If both day of month and day of week are restricted (don't start with `*`), a day matches when either matches.
- `from` is a `Date`. The result is the first matching minute strictly after `from`, as a `Date` with zero seconds. All in UTC.
- Return `null` if nothing matches within the next 8 years.
- Throw a `RangeError` for anything invalid: wrong number of fields, values out of range, reversed ranges, a step of 0, empty list items.

`npm test` must pass. Don't change the tests.
