-- Krewire Ecosystem Database Initialization Script
-- Executed on container first run by PostgreSQL entrypoint.
-- Creates isolated logical databases for each platform layer (ADR-E8P9D).

CREATE DATABASE krewire_auth;
CREATE DATABASE krewire_cloud;
CREATE DATABASE krewire_dash;
CREATE DATABASE krewire_forge;

-- Grant permissions to default user
GRANT ALL PRIVILEGES ON DATABASE krewire_auth TO postgres;
GRANT ALL PRIVILEGES ON DATABASE krewire_cloud TO postgres;
GRANT ALL PRIVILEGES ON DATABASE krewire_dash TO postgres;
GRANT ALL PRIVILEGES ON DATABASE krewire_forge TO postgres;
