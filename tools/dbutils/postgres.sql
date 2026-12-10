
CREATE COLLATION IF NOT EXISTS nocase (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
CREATE OR REPLACE FUNCTION pb_json(value text) RETURNS jsonb
LANGUAGE plpgsql IMMUTABLE AS $$
BEGIN
    IF value IS NULL THEN RETURN NULL; END IF;
    RETURN value::jsonb;
EXCEPTION WHEN invalid_text_representation THEN RETURN to_jsonb(value);
END $$;
CREATE OR REPLACE FUNCTION pb_array(value text) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN jsonb_typeof(pb_json(value)) = 'array' THEN pb_json(value)
                WHEN value IS NULL OR value = '' THEN '[]'::jsonb
                ELSE jsonb_build_array(pb_json(value)) END
$$;
CREATE OR REPLACE FUNCTION pb_each(input text) RETURNS TABLE(value text)
LANGUAGE sql IMMUTABLE AS $$ SELECT jsonb_array_elements_text(pb_array(input)) $$;
CREATE OR REPLACE FUNCTION pb_number(value text) RETURNS numeric
LANGUAGE plpgsql IMMUTABLE AS $$
BEGIN RETURN value::numeric;
EXCEPTION WHEN invalid_text_representation OR numeric_value_out_of_range THEN RETURN NULL;
END $$;

-- PocketBase filter date formatting, implemented on PostgreSQL timestamps.
-- Unsupported formats/modifiers return NULL, like SQLite strftime.
CREATE OR REPLACE FUNCTION pb_strftime(fmt text, VARIADIC args text[]) RETURNS text
LANGUAGE plpgsql STABLE AS $$
DECLARE
    dt timestamp;
    val text := COALESCE(args[1], 'now');
    modifier text;
    numeric_value numeric;
    result text := '';
    spec text;
    i integer := 1;
    j integer;
BEGIN
    IF fmt IS NULL OR (array_length(args, 1) > 0 AND args[1] IS NULL) THEN RETURN NULL; END IF;
    IF val = 'now' THEN dt := clock_timestamp() AT TIME ZONE 'UTC';
    ELSIF val ~ '^[-+]?[0-9]+(\.[0-9]+)?$' THEN
        numeric_value := val::numeric;
        IF 'unixepoch' = ANY(args) OR ('auto' = ANY(args) AND (numeric_value < 0 OR numeric_value > 5373484.499999)) THEN
            dt := to_timestamp(numeric_value::double precision) AT TIME ZONE 'UTC';
        ELSE
            dt := timestamp '2000-01-01 12:00:00' + ((numeric_value - 2451545.0)::double precision * interval '1 day');
        END IF;
    ELSIF val ~ '^\d\d:\d\d' THEN dt := date '2000-01-01' + val::time;
    ELSE dt := val::timestamptz AT TIME ZONE 'UTC';
    END IF;
    IF array_length(args, 1) > 1 THEN
        FOR j IN 2..array_length(args, 1) LOOP
            modifier := lower(args[j]);
            IF modifier IN ('unixepoch', 'julianday', 'auto', 'utc', 'localtime', 'subsec', 'subsecond', 'ceiling', 'floor') THEN CONTINUE;
            ELSIF modifier = 'start of day' THEN dt := date_trunc('day', dt);
            ELSIF modifier = 'start of month' THEN dt := date_trunc('month', dt);
            ELSIF modifier = 'start of year' THEN dt := date_trunc('year', dt);
            ELSIF modifier ~ '^weekday [0-6]$' THEN
                dt := dt + ((right(modifier,1)::int - extract(dow from dt)::int + 7) % 7) * interval '1 day';
            ELSIF modifier ~ '^[-+][0-9]+(\.[0-9]+)? (second|minute|hour|day|month|year)s?$' THEN dt := dt + modifier::interval;
            ELSIF modifier ~ '^[-+]\d\d:\d\d(:\d\d(\.\d+)?)?$' THEN dt := dt + modifier::interval;
            ELSE RETURN NULL;
            END IF;
        END LOOP;
    END IF;
    WHILE i <= length(fmt) LOOP
        spec := substr(fmt, i, 1);
        IF spec <> '%' THEN result := result || spec;
        ELSE
            i := i + 1;
            spec := substr(fmt, i, 1);
            CASE spec
                WHEN '%' THEN result := result || '%';
                WHEN 'Y' THEN result := result || to_char(dt, 'YYYY');
                WHEN 'm' THEN result := result || to_char(dt, 'MM');
                WHEN 'd' THEN result := result || to_char(dt, 'DD');
                WHEN 'e' THEN result := result || to_char(dt, 'FMDD');
                WHEN 'H' THEN result := result || to_char(dt, 'HH24');
                WHEN 'k' THEN result := result || to_char(dt, 'FMHH24');
                WHEN 'I' THEN result := result || to_char(dt, 'HH12');
                WHEN 'l' THEN result := result || to_char(dt, 'FMHH12');
                WHEN 'M' THEN result := result || to_char(dt, 'MI');
                WHEN 'S' THEN result := result || to_char(dt, 'SS');
                WHEN 'f' THEN result := result || to_char(dt, 'SS.MS');
                WHEN 'j' THEN result := result || to_char(dt, 'DDD');
                WHEN 'w' THEN result := result || extract(dow from dt)::int::text;
                WHEN 'u' THEN result := result || extract(isodow from dt)::int::text;
                WHEN 'V' THEN result := result || to_char(dt, 'IW');
                WHEN 'G' THEN result := result || to_char(dt, 'IYYY');
                WHEN 'g' THEN result := result || right(to_char(dt, 'IYYY'), 2);
                WHEN 'W' THEN result := result || lpad(((extract(doy from dt)::int - extract(isodow from dt)::int + 7) / 7)::text, 2, '0');
                WHEN 'U' THEN result := result || lpad(((extract(doy from dt)::int - extract(dow from dt)::int + 6) / 7)::text, 2, '0');
                WHEN 'p' THEN result := result || to_char(dt, 'AM');
                WHEN 'P' THEN result := result || lower(to_char(dt, 'AM'));
                WHEN 'F' THEN result := result || to_char(dt, 'YYYY-MM-DD');
                WHEN 'T' THEN result := result || to_char(dt, 'HH24:MI:SS');
                WHEN 'R' THEN result := result || to_char(dt, 'HH24:MI');
                WHEN 'D' THEN result := result || to_char(dt, 'MM/DD/YY');
                WHEN 's' THEN result := result || floor(extract(epoch from dt))::bigint::text;
                WHEN 'J' THEN result := result || (extract(epoch from dt) / 86400 + 2440587.5)::text;
                ELSE RETURN NULL;
            END CASE;
        END IF;
        i := i + 1;
    END LOOP;
    RETURN result;
EXCEPTION WHEN invalid_datetime_format OR datetime_field_overflow OR invalid_text_representation OR numeric_value_out_of_range THEN RETURN NULL;
END $$;

-- STRICT prevents PostgreSQL's null-ignoring least/greatest behavior from
-- treating a missing/invalid coordinate as a real point.
CREATE OR REPLACE FUNCTION pb_geo_distance(lon_a double precision, lat_a double precision,
                                           lon_b double precision, lat_b double precision)
RETURNS double precision LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT 6371 * acos(least(1.0, greatest(-1.0,
        cos(radians(lat_a)) * cos(radians(lat_b)) * cos(radians(lon_b)-radians(lon_a))
        + sin(radians(lat_a)) * sin(radians(lat_b)))))
$$;

-- PostgreSQL variadic arguments cannot be omitted without an exact overload.
CREATE OR REPLACE FUNCTION pb_strftime(fmt text) RETURNS text
LANGUAGE sql STABLE AS $$ SELECT pb_strftime(fmt, 'now') $$;
