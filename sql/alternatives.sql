-- One row per Springer Nature (SN) DOI that has an open access copy hosted elsewhere.
-- Output: the table nosn-doi.oa.nosn_alternative, replaced on every run, with doi (lower
-- case, no resolver), url, work_id (the OpenAlex work, for joining to the CWTS tables),
-- plus columns that explain the choice.
--
-- Source: CWTS relational OpenAlex database, public on BigQuery, location EU.
-- To use another release, replace openalex_2026aug throughout.
-- Column names follow github.com/CWTSLeiden/CWTS-OpenAlex-databases, tag 2026aug.
-- Text columns there are case-insensitive (collation und:ci), which the REGEXP functions
-- do not accept, so COLLATE(column, '') removes the collation where a column is read.

CREATE OR REPLACE TABLE `nosn-doi.oa.nosn_alternative` AS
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
      '10.21203', '10.26777', '10.26778', '10.33283' ] AS sn_prefixes,

    -- Hosts run by Springer Nature, including Research Square, Cureus, Atlantis
    -- Press and protocols.io. "springer" also catches springeropen.com,
    -- springernature.figshare.com and library proxies such as link-springer-com.x.edu.
    r'springer|biomedcentral|(^|[.-])nature[.-]com|palgrave|researchsquare|cureus|atlantis-press|(^|\.)(protocols\.io|rdcu\.be|apress\.com|metzlerverlag\.de|spektrum\.de|adisonline\.com)$' AS sn_hosts,

    -- Hosts that only describe an article and link back to the publisher.
    r'(^|\.)(doaj\.org|pubmed\.ncbi\.nlm\.nih\.gov)$' AS metadata_hosts,

    -- Repositories whose name marks them as a university's. Used only when OpenAlex
    -- does not know which institution runs the repository.
    r'(?i)universi|college|hochschule|polytech|politec|institute of technology' AS university_names,

    -- Large, stable full-text repositories, next in line after university ones.
    r'(^|\.)(pmc\.ncbi\.nlm\.nih\.gov|europepmc\.org|arxiv\.org)$' AS major_hosts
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
    COLLATE(s.source, '') AS source,
    s.host_organization_publisher_id IS NOT NULL AS has_publisher,
    sn.publisher_id IS NOT NULL AS is_sn,
    -- A repository run by a university, but not a preprint server.
    COALESCE(
      st.source_type = 'repository'
      AND NOT COALESCE(s.is_preprint_repository, FALSE)
      AND IF(s.host_organization_institution_id IS NULL,
        REGEXP_CONTAINS(COLLATE(s.source, ''), university_names),
        it.institution_type = 'education'),
      FALSE) AS is_university
  FROM `cwts-leiden.openalex_2026aug.source` AS s
  LEFT JOIN sn_publisher AS sn ON s.host_organization_publisher_id = sn.publisher_id
  LEFT JOIN `cwts-leiden.openalex_2026aug.source_type` AS st ON s.source_type_id = st.source_type_id
  LEFT JOIN `cwts-leiden.openalex_2026aug.institution` AS i
    ON s.host_organization_institution_id = i.institution_id
  LEFT JOIN `cwts-leiden.openalex_2026aug.institution_type` AS it
    ON i.institution_type_id = it.institution_type_id
  CROSS JOIN settings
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
),
sn_doi AS (
  SELECT work_id, doi
  FROM doi_judged
  GROUP BY work_id, doi
  HAVING IF(LOGICAL_OR(from_location), LOGICAL_OR(from_location AND is_sn), LOGICAL_OR(is_sn))
),

-- ---------------------------------------------------------------- OA copies elsewhere
oa_url AS (
  SELECT
    l.work_id,
    l.location_seq,
    l.version_id,
    l.source_id,
    u.is_pdf,
    -- PubMed Central: go straight to the current address and save two redirects.
    COALESCE(
      CONCAT('https://pmc.ncbi.nlm.nih.gov/articles/PMC',
        REGEXP_EXTRACT(u.url, r'^https?://(?:www\.|pmc\.)?ncbi\.nlm\.nih\.gov/(?:pmc/)?articles/(?:PMC)?([0-9]+)'),
        '/'),
      -- arXiv: skip the redirects from http and from doi.org.
      CONCAT('https://arxiv.org/abs/',
        REGEXP_EXTRACT(u.url, r'(?i)^https?://(?:(?:www\.)?arxiv\.org/abs|(?:dx\.)?doi\.org/10\.48550)/(?:arxiv\.)?(.+)$')),
      u.url) AS url
  FROM `cwts-leiden.openalex_2026aug.work_location` AS l
  CROSS JOIN UNNEST([
    STRUCT(COLLATE(l.landing_page_url, '') AS url, 0 AS is_pdf),
    STRUCT(COLLATE(l.pdf_url, '') AS url, 1 AS is_pdf)
  ]) AS u
  WHERE l.is_oa
    -- 2000 characters is where the CWTS database cuts URLs off.
    AND LENGTH(u.url) < 2000
    AND REGEXP_CONTAINS(u.url, r'^https?://[^\s<>"]+$')
),
candidate AS (
  SELECT
    o.*,
    s.source,
    COALESCE(s.is_university, FALSE) AS is_university,
    COLLATE(v.version, '') AS version,
    REGEXP_EXTRACT(LOWER(o.url), r'^https?://([^/:?#]+)') AS host,
    REGEXP_EXTRACT(LOWER(o.url), r'^https?://(?:dx\.|www\.)?doi\.org/(10\.[^?#]+)') AS url_doi
  FROM oa_url AS o
  LEFT JOIN source_info AS s ON o.source_id = s.source_id
  LEFT JOIN `cwts-leiden.openalex_2026aug.version` AS v ON o.version_id = v.version_id
  WHERE NOT COALESCE(s.is_sn, FALSE)
),
ranked AS (
  SELECT
    d.doi, c.url, d.work_id, c.version, c.source, c.is_university,
    ROW_NUMBER() OVER (
      PARTITION BY d.doi
      ORDER BY
        -- 1. published version, then accepted manuscript, then preprint. A university
        --    copy of unknown version may be the published one, so it precedes preprints.
        CASE
          WHEN c.version = 'publishedVersion' THEN 1
          WHEN c.version = 'acceptedVersion' THEN 2
          WHEN c.version IS NULL AND c.is_university THEN 3
          WHEN c.version = 'submittedVersion' THEN 4
          ELSE 5
        END,
        -- 2. university repositories first, then large, stable repositories
        CASE
          WHEN c.is_university THEN 1
          WHEN REGEXP_CONTAINS(c.host, major_hosts) THEN 2
          ELSE 3
        END,
        -- 3. landing page before bare PDF, as doi.org does (use DESC to prefer PDFs)
        c.is_pdf,
        -- 4. fixed order, so that reruns give the same answer
        c.location_seq, c.work_id, c.url
    ) AS choice
  FROM sn_doi AS d
  JOIN candidate AS c ON d.work_id = c.work_id
  CROSS JOIN settings
  WHERE NOT REGEXP_CONTAINS(c.host, sn_hosts)
    AND NOT REGEXP_CONTAINS(c.host, metadata_hosts)
    AND (c.url_doi IS NULL OR (
      c.url_doi != d.doi
      AND REGEXP_EXTRACT(c.url_doi, r'^[^/]+') NOT IN UNNEST(sn_prefixes)))
)
SELECT doi, url, work_id, version, source, is_university
FROM ranked
WHERE choice = 1
