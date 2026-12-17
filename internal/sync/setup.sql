-- KeyRoute Supabase sync schema
-- Run this once in your Supabase project: SQL Editor -> New query -> paste -> Run.
-- It creates private per-user tables protected by Row Level Security. All
-- provider/local API keys are encrypted client-side with your sync passphrase;
-- the database only stores ciphertext.

create extension if not exists pgcrypto;

-- ---------------------------------------------------------------------------
-- Tables
-- ---------------------------------------------------------------------------

create table if not exists public.keyroute_workspaces (
  user_id uuid primary key references auth.users(id) on delete cascade,
  kdf_salt text not null,
  verifier text not null,
  created_at timestamptz not null default now()
);

create table if not exists public.keyroute_devices (
  user_id uuid not null references auth.users(id) on delete cascade,
  device_id text not null,
  device_name text not null default '',
  last_seen_at timestamptz not null default now(),
  primary key (user_id, device_id)
);

create table if not exists public.keyroute_sessions (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references auth.users(id) on delete cascade,
  code text not null,
  name text not null default 'Sync session',
  max_devices integer not null check (max_devices between 1 and 16),
  status text not null default 'active' check (status in ('active', 'closed')),
  created_at timestamptz not null default now(),
  closed_at timestamptz,
  unique (user_id, code)
);

create table if not exists public.keyroute_session_members (
  session_id uuid not null references public.keyroute_sessions(id) on delete cascade,
  user_id uuid not null references auth.users(id) on delete cascade,
  device_id text not null,
  device_name text not null default '',
  joined_at timestamptz not null default now(),
  left_at timestamptz,
  primary key (session_id, device_id)
);

create table if not exists public.keyroute_records (
  user_id uuid not null references auth.users(id) on delete cascade,
  collection text not null,
  record_id text not null,
  payload jsonb not null default '{}'::jsonb,
  updated_at timestamptz not null default now(),
  deleted boolean not null default false,
  origin_device text not null default '',
  seq bigserial not null,
  primary key (user_id, collection, record_id),
  constraint keyroute_records_collection_check check (collection in (
    'provider', 'model', 'credit', 'api_key', 'project', 'setting', 'notification',
    'usage_event', 'request_log', 'routing_attempt'
  ))
);

create index if not exists keyroute_records_user_seq_idx on public.keyroute_records (user_id, seq);
create index if not exists keyroute_session_members_session_idx on public.keyroute_session_members (session_id, joined_at);

-- Bump seq on every row change so clients can incrementally pull with seq > cursor.
create or replace function public.keyroute_bump_record_seq()
returns trigger
language plpgsql
as $$
begin
  if tg_op = 'UPDATE' then
    new.seq := nextval(pg_get_serial_sequence('public.keyroute_records', 'seq'));
  end if;
  return new;
end;
$$;

drop trigger if exists trg_keyroute_bump_record_seq on public.keyroute_records;
create trigger trg_keyroute_bump_record_seq
before update on public.keyroute_records
for each row execute function public.keyroute_bump_record_seq();

-- ---------------------------------------------------------------------------
-- Row Level Security: every row is private to auth.uid()
-- ---------------------------------------------------------------------------

alter table public.keyroute_workspaces enable row level security;
alter table public.keyroute_devices enable row level security;
alter table public.keyroute_sessions enable row level security;
alter table public.keyroute_session_members enable row level security;
alter table public.keyroute_records enable row level security;

drop policy if exists keyroute_workspaces_own on public.keyroute_workspaces;
create policy keyroute_workspaces_own on public.keyroute_workspaces
  for all using (user_id = auth.uid()) with check (user_id = auth.uid());

drop policy if exists keyroute_devices_own on public.keyroute_devices;
create policy keyroute_devices_own on public.keyroute_devices
  for all using (user_id = auth.uid()) with check (user_id = auth.uid());

drop policy if exists keyroute_sessions_own on public.keyroute_sessions;
create policy keyroute_sessions_own on public.keyroute_sessions
  for all using (user_id = auth.uid()) with check (user_id = auth.uid());

drop policy if exists keyroute_session_members_own on public.keyroute_session_members;
create policy keyroute_session_members_own on public.keyroute_session_members
  for all using (user_id = auth.uid()) with check (user_id = auth.uid());

drop policy if exists keyroute_records_own on public.keyroute_records;
create policy keyroute_records_own on public.keyroute_records
  for all using (user_id = auth.uid()) with check (user_id = auth.uid());

-- Explicit Data API grants (RLS still restricts every row to auth.uid()).
grant select, insert, update, delete on public.keyroute_workspaces to authenticated;
grant select, insert, update, delete on public.keyroute_devices to authenticated;
grant select, insert, update, delete on public.keyroute_sessions to authenticated;
grant select, insert, update, delete on public.keyroute_session_members to authenticated;
grant select, insert, update, delete on public.keyroute_records to authenticated;
grant usage, select on sequence public.keyroute_records_seq_seq to authenticated;

-- ---------------------------------------------------------------------------
-- RPC: conditional last-write-wins push (idempotent, never double counts)
-- ---------------------------------------------------------------------------

create or replace function public.keyroute_push_records(p_records jsonb)
returns void
language plpgsql
security definer
set search_path = public
as $$
declare
  uid uuid := auth.uid();
  r jsonb;
begin
  if uid is null then
    raise exception 'not authenticated';
  end if;
  if p_records is null or jsonb_typeof(p_records) <> 'array' then
    raise exception 'p_records must be a JSON array';
  end if;
  for r in select value from jsonb_array_elements(p_records) loop
    insert into public.keyroute_records as kr (user_id, collection, record_id, payload, updated_at, deleted, origin_device)
    values (
      uid,
      r->>'collection',
      r->>'record_id',
      coalesce(r->'payload', '{}'::jsonb),
      coalesce((r->>'updated_at')::timestamptz, now()),
      coalesce((r->>'deleted')::boolean, false),
      coalesce(r->>'origin_device', '')
    )
    on conflict (user_id, collection, record_id) do update set
      payload = excluded.payload,
      updated_at = excluded.updated_at,
      deleted = excluded.deleted,
      origin_device = excluded.origin_device
    where kr.updated_at < excluded.updated_at
       or (kr.updated_at = excluded.updated_at
           and kr.deleted = false
           and excluded.deleted = true);

    if coalesce(r->>'origin_device', '') <> '' then
      insert into public.keyroute_devices (user_id, device_id, last_seen_at)
      values (uid, r->>'origin_device', now())
      on conflict (user_id, device_id) do update set last_seen_at = now();
    end if;
  end loop;
end;
$$;

-- ---------------------------------------------------------------------------
-- RPC: session rooms with atomic PC capacity enforcement
-- ---------------------------------------------------------------------------

create or replace function public.keyroute_create_session(
  p_name text,
  p_code text,
  p_max_devices integer,
  p_device_id text,
  p_device_name text
)
returns public.keyroute_sessions
language plpgsql
security definer
set search_path = public
as $$
declare
  uid uuid := auth.uid();
  s public.keyroute_sessions;
begin
  if uid is null then raise exception 'not authenticated'; end if;
  if p_max_devices is null or p_max_devices < 1 or p_max_devices > 16 then
    raise exception 'session PC limit must be between 1 and 16';
  end if;
  if coalesce(trim(p_device_id), '') = '' then raise exception 'device id is required'; end if;
  begin
    insert into public.keyroute_sessions (user_id, code, name, max_devices)
    values (
      uid,
      upper(trim(p_code)),
      coalesce(nullif(trim(p_name), ''), 'Sync session'),
      p_max_devices
    )
    returning * into s;
  exception when unique_violation then
    raise exception 'session code already in use';
  end;
  insert into public.keyroute_session_members (session_id, user_id, device_id, device_name)
  values (s.id, uid, p_device_id, coalesce(p_device_name, ''));
  insert into public.keyroute_devices (user_id, device_id, device_name, last_seen_at)
  values (uid, p_device_id, coalesce(p_device_name, ''), now())
  on conflict (user_id, device_id) do update
    set device_name = excluded.device_name, last_seen_at = now();
  return s;
end;
$$;

create or replace function public.keyroute_join_session(
  p_code text,
  p_device_id text,
  p_device_name text
)
returns public.keyroute_sessions
language plpgsql
security definer
set search_path = public
as $$
declare
  uid uuid := auth.uid();
  s public.keyroute_sessions;
  active_count integer;
  existing public.keyroute_session_members;
begin
  if uid is null then raise exception 'not authenticated'; end if;
  if coalesce(trim(p_device_id), '') = '' then raise exception 'device id is required'; end if;

  select * into s from public.keyroute_sessions
  where user_id = uid and code = upper(trim(p_code))
  for update;
  if not found then raise exception 'session not found'; end if;
  if s.status <> 'active' then raise exception 'session is closed'; end if;

  select * into existing from public.keyroute_session_members
  where session_id = s.id and device_id = p_device_id;
  if existing.device_id is not null and existing.left_at is null then
    update public.keyroute_session_members
      set device_name = coalesce(p_device_name, device_name)
      where session_id = s.id and device_id = p_device_id;
    return s;
  end if;

  select count(*) into active_count from public.keyroute_session_members
  where session_id = s.id and user_id = uid and left_at is null;

  if active_count >= s.max_devices then
    raise exception 'session PC limit reached (% of %)', active_count, s.max_devices;
  end if;

  if existing.device_id is not null then
    update public.keyroute_session_members
      set left_at = null, joined_at = now(), device_name = coalesce(p_device_name, device_name)
      where session_id = s.id and device_id = p_device_id;
  else
    insert into public.keyroute_session_members (session_id, user_id, device_id, device_name)
    values (s.id, uid, p_device_id, coalesce(p_device_name, ''));
  end if;

  insert into public.keyroute_devices (user_id, device_id, device_name, last_seen_at)
  values (uid, p_device_id, coalesce(p_device_name, ''), now())
  on conflict (user_id, device_id) do update
    set device_name = excluded.device_name, last_seen_at = now();
  return s;
end;
$$;

create or replace function public.keyroute_leave_session(
  p_session_id uuid,
  p_device_id text
)
returns void
language plpgsql
security definer
set search_path = public
as $$
declare
  uid uuid := auth.uid();
  remaining integer;
begin
  if uid is null then raise exception 'not authenticated'; end if;
  update public.keyroute_session_members
    set left_at = now()
    where session_id = p_session_id and user_id = uid and device_id = p_device_id and left_at is null;
  select count(*) into remaining from public.keyroute_session_members
    where session_id = p_session_id and user_id = uid and left_at is null;
  if remaining = 0 then
    update public.keyroute_sessions
      set status = 'closed', closed_at = coalesce(closed_at, now())
      where id = p_session_id and user_id = uid and status = 'active';
  end if;
end;
$$;

create or replace function public.keyroute_close_session(p_session_id uuid)
returns void
language plpgsql
security definer
set search_path = public
as $$
declare
  uid uuid := auth.uid();
begin
  if uid is null then raise exception 'not authenticated'; end if;
  update public.keyroute_sessions
    set status = 'closed', closed_at = coalesce(closed_at, now())
    where id = p_session_id and user_id = uid;
  update public.keyroute_session_members
    set left_at = coalesce(left_at, now())
    where session_id = p_session_id and user_id = uid;
end;
$$;

grant execute on function public.keyroute_push_records(jsonb) to authenticated;
grant execute on function public.keyroute_create_session(text, text, integer, text, text) to authenticated;
grant execute on function public.keyroute_join_session(text, text, text) to authenticated;
grant execute on function public.keyroute_leave_session(uuid, text) to authenticated;
grant execute on function public.keyroute_close_session(uuid) to authenticated;

-- Ask PostgREST (Supabase's REST API) to pick up the new tables/functions now.
notify pgrst, 'reload schema';
