-- Normalize legacy Kenyan phone formats to E.164 before auth lookups and
-- WhatsApp dispatch. Existing malformed values are left untouched for review.
DO $$
BEGIN
    IF EXISTS (
        SELECT canonical_phone
        FROM (
            SELECT CASE
                WHEN phone ~ '^\+254[17][0-9]{8}$' THEN phone
                WHEN phone ~ '^254[17][0-9]{8}$' THEN '+' || phone
                WHEN phone ~ '^0[17][0-9]{8}$' THEN '+254' || substring(phone FROM 2)
                WHEN phone ~ '^[17][0-9]{8}$' THEN '+254' || phone
            END AS canonical_phone
            FROM users
        ) normalized
        WHERE canonical_phone IS NOT NULL
        GROUP BY canonical_phone
        HAVING COUNT(*) > 1
    ) THEN
        RAISE EXCEPTION 'Duplicate user phone numbers found after E.164 normalization';
    END IF;
END $$;

UPDATE users
SET phone = CASE
    WHEN phone ~ '^\+254[17][0-9]{8}$' THEN phone
    WHEN phone ~ '^254[17][0-9]{8}$' THEN '+' || phone
    WHEN phone ~ '^0[17][0-9]{8}$' THEN '+254' || substring(phone FROM 2)
    WHEN phone ~ '^[17][0-9]{8}$' THEN '+254' || phone
    ELSE phone
END
WHERE phone ~ '^\+254[17][0-9]{8}$'
   OR phone ~ '^254[17][0-9]{8}$'
   OR phone ~ '^0[17][0-9]{8}$'
   OR phone ~ '^[17][0-9]{8}$';
