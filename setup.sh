#!/usr/bin/env bash
set -euo pipefail

cpu=false
external_embed=false
with_grafana=false
no_start=false
while ((${#})); do
  case "${1}" in
    --cpu) cpu=true ;;
    --external-embed) external_embed=true ;;
    --with-grafana) with_grafana=true ;;
    --no-start) no_start=true ;;
    *) printf 'Unknown option: %s\n' "${1}" >&2; exit 2 ;;
  esac
  shift
done

command -v docker >/dev/null 2>&1 || { echo 'Docker CLI not found. Install Docker, then rerun setup.' >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo 'curl is required for the Milvus health check and password rotation.' >&2; exit 1; }
docker compose version >/dev/null

root_dir=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
cd "${root_dir}"

random_secret() {
  local entropy
  if command -v openssl >/dev/null 2>&1; then
    entropy=$(openssl rand -hex 24)
  elif command -v python3 >/dev/null 2>&1; then
    entropy=$(python3 -c 'import secrets; print(secrets.token_hex(24))')
  else
    echo 'Need openssl or python3 to generate secrets.' >&2
    return 1
  fi
  printf 'A%sa7!' "${entropy}"
}

get_env() { awk -F= -v key="${1}" '$1 == key {sub(/^[^=]*=/, ""); print; exit}' .env; }
set_env() {
  local key=${1} value=${2}
  if ! grep -q "^${key}=" .env; then
    printf '\n%s=%s\n' "${key}" "${value}" >> .env
    return
  fi
  if sed --version >/dev/null 2>&1; then
    sed -i -E "s|^${key}=.*$|${key}=${value}|" .env
  else
    sed -i '' -E "s|^${key}=.*$|${key}=${value}|" .env
  fi
}

[[ -f .env ]] || { umask 077; cp .env.example .env; }
milvus_user=$(get_env MILVUS_USER)
[[ -n "${milvus_user}" ]] || { milvus_user=root; set_env MILVUS_USER "${milvus_user}"; }
milvus_password=$(get_env MILVUS_PASSWORD)
if [[ -z "${milvus_password}" ]]; then milvus_password=$(random_secret); set_env MILVUS_PASSWORD "${milvus_password}"; fi
grafana_password=$(get_env GRAFANA_ADMIN_PASSWORD)
if [[ -z "${grafana_password}" ]]; then grafana_password=$(random_secret); set_env GRAFANA_ADMIN_PASSWORD "${grafana_password}"; fi
chmod 600 .env

if ! ${cpu} && ! ${external_embed}; then
  if nvidia-smi >/dev/null 2>&1; then
    echo 'NVIDIA GPU detected; using GPU TEI image.'
  else
    cpu=true
    echo 'NVIDIA GPU not detected; selecting CPU TEI override.'
  fi
fi

compose_args=(-f docker-compose.yml)
${cpu} && compose_args+=(-f docker-compose.cpu.yml)
${with_grafana} && compose_args+=(--profile grafana)
services=(milvus exporter prometheus)
${external_embed} || services=(milvus embed exporter prometheus)
${with_grafana} && services+=(grafana)

json_quote() {
  local value=${1}
  value=${value//\\/\\\\}
  value=${value//\"/\\\"}
  value=${value//$'\r'/\\r}
  value=${value//$'\n'/\\n}
  value=${value//$'\t'/\\t}
  printf '"%s"' "${value}"
}

curl_quote() {
  local value=${1}
  value=${value//\\/\\\\}
  value=${value//\"/\\\"}
  value=${value//$'\r'/\\r}
  value=${value//$'\n'/\\n}
  printf '%s' "${value}"
}

milvus_post() {
  local url=${1} user=${2} password=${3} body=${4} config
  config=$(
    printf 'url = "%s"\n' "$(curl_quote "${url}")"
    printf 'request = "POST"\n'
    printf 'header = "Content-Type: application/json"\n'
    printf 'header = "Authorization: Bearer %s"\n' "$(curl_quote "${user}:${password}")"
    printf 'data = "%s"\n' "$(curl_quote "${body}")"
  )
  printf '%s\n' "${config}" | curl --noproxy '*' --silent --show-error --max-time 3 --config -
}

test_milvus_credential() {
  local response
  response=$(milvus_post http://127.0.0.1:19530/v2/vectordb/collections/list "${1}" "${2}" '{}') || return 1
  grep -Eq '"code"[[:space:]]*:[[:space:]]*0' <<<"${response}"
}

rotate_milvus_password() {
  if test_milvus_credential "${milvus_user}" "${milvus_password}"; then
    echo 'Milvus password already matches .env.'
    return
  fi
  if ! test_milvus_credential root Milvus; then
    echo 'Milvus API is reachable, but neither default nor .env credentials were accepted. Check .env and Milvus user configuration.' >&2
    return 1
  fi
  [[ ${milvus_user} == root ]] || { echo 'First-boot password rotation requires MILVUS_USER=root.' >&2; return 1; }
  local user_json password_json body response
  user_json=$(json_quote root)
  password_json=$(json_quote "${milvus_password}")
  body="{\"userName\":${user_json},\"password\":\"Milvus\",\"newPassword\":${password_json}}"
  response=$(milvus_post http://127.0.0.1:19530/v2/vectordb/users/update_password root Milvus "${body}") || { echo 'Milvus password rotation request failed.' >&2; return 1; }
  grep -Eq '"code"[[:space:]]*:[[:space:]]*0' <<<"${response}" || { echo 'Milvus rejected the default password rotation request.' >&2; return 1; }
  test_milvus_credential root "${milvus_password}" || { echo 'Milvus did not accept the configured password after rotation.' >&2; return 1; }
  echo 'Milvus default password rotated; restarting exporter.'
  docker compose "${compose_args[@]}" restart exporter >/dev/null
}

if ${no_start}; then
  echo 'Secrets prepared in .env; containers were not started.'
else
  docker info >/dev/null
  echo "Starting services: ${services[*]}"
  docker compose "${compose_args[@]}" up -d "${services[@]}"
  ready=false
  for _ in {1..40}; do
    if test_milvus_credential "${milvus_user}" "${milvus_password}" || test_milvus_credential root Milvus; then ready=true; break; fi
    sleep 3
  done
  ${ready} || { echo 'Milvus did not become healthy at 127.0.0.1:19530.' >&2; exit 1; }
  rotate_milvus_password
fi

echo
echo 'IContext stack is configured.'
echo 'Milvus REST:   http://127.0.0.1:19530'
if ! ${external_embed}; then echo 'Embedding API: http://127.0.0.1:8081'; else echo 'Embedding: configure an external compatible API in IContext Server.'; fi
echo 'Prometheus:    http://127.0.0.1:9090'
${with_grafana} && echo 'Grafana:       http://127.0.0.1:3000'
echo 'Credentials are stored in .env; do not commit that file.'
echo 'Next step: configure IContext Server with the Milvus and embedding endpoints, then pair the Windows client.'
