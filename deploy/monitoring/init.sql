-- Local Compose credentials. Grafana cannot change the collected samples.
CREATE ROLE grafana_reader LOGIN PASSWORD 'local-reader';
CREATE ROLE telegraf_writer LOGIN PASSWORD 'local-writer';
CREATE TABLE mops_events_total (
  time timestamptz NOT NULL,
  service text NOT NULL,
  operation text NOT NULL,
  result text NOT NULL,
  counter double precision NOT NULL
);
CREATE TABLE mops_state (
  time timestamptz NOT NULL,
  service text NOT NULL,
  item text NOT NULL,
  gauge double precision NOT NULL
);
CREATE INDEX events_time ON mops_events_total (time);
CREATE INDEX state_time ON mops_state (time);
GRANT INSERT, SELECT ON mops_events_total, mops_state TO telegraf_writer;
GRANT SELECT ON mops_events_total, mops_state TO grafana_reader;
