-- Timezone in which a series repeats when it differs from the family timezone (for
-- example an imported series defined in UTC or another zone). NULL = family timezone.
ALTER TABLE events ADD COLUMN rrule_tz VARCHAR(64) NULL AFTER rrule;
