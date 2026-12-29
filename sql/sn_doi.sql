-- All Springer Nature (SN) DOIs in OpenAlex, with or without an open access copy elsewhere.
-- Output: the table nosn-doi.oa.sn_doi, replaced on every run, with doi (lower case, no
-- resolver) and work_id (the OpenAlex work, for joining to the CWTS tables).
-- One row per DOI and work. OpenAlex can link a DOI to several works, so count DOIs with
-- COUNT(DISTINCT doi).
--
-- Run this before alternatives.sql, which reads this table. The publisher ID, the DOI
-- prefixes and sn_publisher are also in that file: change them in both.
--
-- Source: CWTS relational OpenAlex database, public on BigQuery, location EU.
-- To use another release, replace openalex_2026aug throughout.
-- Column names follow github.com/CWTSLeiden/CWTS-OpenAlex-databases, tag 2026aug.
-- Text columns there are case-insensitive (collation und:ci), which the REGEXP functions
-- do not accept, so COLLATE(column, '') removes the collation where a column is read.

CREATE OR REPLACE TABLE `nosn-doi.oa.sn_doi` AS
WITH
-- ---------------------------------------------------------------- settings
settings AS (
  SELECT
    4310319965 AS sn_publisher_id,          -- OpenAlex P4310319965, Springer Nature

    -- DOI prefixes Crossref lists for Springer Nature (member 297), plus Atlantis
    -- Press (10.2991). Used only when OpenAlex does not know the publisher, for
    -- example books and Research Square preprints.
    [ '10.1007', '10.1013', '10.1023', '10.1038', '10.1057', '10.1065', '10.1114',
      '10.1140', '10.1186', '10.1208', '10.1245', '10.1251', '10.1361', '10.1365',
      '10.1379', '10.1381', '10.1385', '10.1557', '10.1617', '10.2165', '10.2991',
      '10.3758', '10.3858', '10.4056', '10.4076', '10.4333', '10.5052', '10.5819',
      '10.7123', '10.7603', '10.7759', '10.17269', '10.17504', '10.19150',
      '10.21203', '10.26777', '10.26778', '10.33283' ] AS sn_prefixes
),

-- ---------------------------------------------------------------- publishers and sources
sn_publisher AS (
  SELECT p.publisher_id
  FROM `cwts-leiden.openalex_2026aug.publisher` AS p
  LEFT JOIN `cwts-leiden.openalex_2026aug.publisher` AS parent
    ON p.parent_publisher_id = parent.publisher_id
  LEFT JOIN `cwts-leiden.openalex_2026aug.publisher` AS grandparent
    ON parent.parent_publisher_id = grandparent.publisher_id
  CROSS JOIN settings
  WHERE p.publisher_id = sn_publisher_id
    OR p.parent_publisher_id = sn_publisher_id
    OR parent.parent_publisher_id = sn_publisher_id
    OR grandparent.parent_publisher_id = sn_publisher_id
),
source_info AS (
  SELECT
    s.source_id,
    s.host_organization_publisher_id IS NOT NULL AS has_publisher,
    sn.publisher_id IS NOT NULL AS is_sn
  FROM `cwts-leiden.openalex_2026aug.source` AS s
  LEFT JOIN sn_publisher AS sn ON s.host_organization_publisher_id = sn.publisher_id
),

-- ---------------------------------------------------------------- which DOIs are SN's
-- A work can carry several DOIs, for example a preprint and an article. Each DOI is
-- judged by the location it belongs to. work.source_id is used only for DOIs that
-- appear in no location, so an arXiv DOI on an SN article is not taken for an SN DOI.
doi_evidence AS (
  SELECT
    work_id,
    REGEXP_EXTRACT(LOWER(COLLATE(id, '')), r'^doi:(?:https?://(?:dx\.)?doi\.org/)?(10\..+)$') AS doi,
    source_id,
    TRUE AS from_location
  FROM `cwts-leiden.openalex_2026aug.work_location`
  WHERE STARTS_WITH(LOWER(id), 'doi:')
  UNION ALL
  SELECT work_id, LOWER(COLLATE(doi, '')), source_id, FALSE
  FROM `cwts-leiden.openalex_2026aug.work`
  WHERE doi IS NOT NULL
),
doi_judged AS (
  SELECT
    e.work_id,
    e.doi,
    e.from_location,
    CASE
      WHEN s.has_publisher THEN s.is_sn
      ELSE REGEXP_EXTRACT(e.doi, r'^[^/]+') IN UNNEST(sn_prefixes)
    END AS is_sn
  FROM doi_evidence AS e
  LEFT JOIN source_info AS s ON e.source_id = s.source_id
  CROSS JOIN settings
  WHERE e.doi IS NOT NULL
    -- A line break inside a DOI would split a line of the exported file.
    AND NOT REGEXP_CONTAINS(e.doi, r'[\x00-\x1f]')
)
SELECT doi, work_id
FROM doi_judged
GROUP BY doi, work_id
HAVING IF(LOGICAL_OR(from_location), LOGICAL_OR(from_location AND is_sn), LOGICAL_OR(is_sn))
