#!/usr/bin/env bash
# Configuración única de GCP para desplegar desde GitHub Actions sin claves (Workload Identity Federation).
# Pensado para correr en Cloud Shell (ya trae gcloud y gh). Es idempotente: se puede volver a ejecutar.
#
#   ./deploy/setup-gcp.sh <PROJECT_ID> [repo ...]
#
# Los repos (por defecto go-scraper) son los que pueden desplegar con la cuenta de servicio.
set -euo pipefail

PROJECT_ID=${1:?uso: setup-gcp.sh <PROJECT_ID> [repo ...]}
shift
REPOS=("${@:-go-scraper}")
OWNER=${GITHUB_OWNER:-facundogirardi}
REGION=${REGION:-us-central1}   # región de nivel 1: aplica la capa gratuita de Cloud Run
AR_REPO=apps
POOL=github
PROVIDER=github
DEPLOYER=github-deployer
RUNTIME=go-scraper-run
HERE=$(cd "$(dirname "$0")" && pwd)

gcloud config set project "$PROJECT_ID" >/dev/null
NUMBER=$(gcloud projects describe "$PROJECT_ID" --format='value(projectNumber)')

echo "==> Habilitando APIs"
gcloud services enable run.googleapis.com artifactregistry.googleapis.com \
  iam.googleapis.com iamcredentials.googleapis.com sts.googleapis.com

echo "==> Artifact Registry ($AR_REPO) con limpieza de imágenes viejas"
gcloud artifacts repositories describe "$AR_REPO" --location "$REGION" >/dev/null 2>&1 ||
  gcloud artifacts repositories create "$AR_REPO" --repository-format docker --location "$REGION" \
    --description "Imágenes de las apps del portfolio"
gcloud artifacts repositories set-cleanup-policies "$AR_REPO" --location "$REGION" \
  --policy "$HERE/cleanup-policy.json" --no-dry-run >/dev/null

echo "==> Cuentas de servicio"
for sa in "$DEPLOYER" "$RUNTIME"; do
  gcloud iam service-accounts describe "$sa@$PROJECT_ID.iam.gserviceaccount.com" >/dev/null 2>&1 ||
    gcloud iam service-accounts create "$sa" --display-name "$sa"
done
DEPLOYER_SA="$DEPLOYER@$PROJECT_ID.iam.gserviceaccount.com"
RUNTIME_SA="$RUNTIME@$PROJECT_ID.iam.gserviceaccount.com"

# El deployer solo puede: desplegar en Cloud Run, subir imágenes a este repo y usar la SA de runtime.
# La SA de runtime no tiene ningún rol: la app no accede a otros servicios de GCP.
gcloud projects add-iam-policy-binding "$PROJECT_ID" --member "serviceAccount:$DEPLOYER_SA" \
  --role roles/run.admin --condition None >/dev/null
gcloud artifacts repositories add-iam-policy-binding "$AR_REPO" --location "$REGION" \
  --member "serviceAccount:$DEPLOYER_SA" --role roles/artifactregistry.writer >/dev/null
gcloud iam service-accounts add-iam-policy-binding "$RUNTIME_SA" \
  --member "serviceAccount:$DEPLOYER_SA" --role roles/iam.serviceAccountUser >/dev/null

echo "==> Workload Identity Federation (solo repos de $OWNER)"
gcloud iam workload-identity-pools describe "$POOL" --location global >/dev/null 2>&1 ||
  gcloud iam workload-identity-pools create "$POOL" --location global --display-name "GitHub Actions"
gcloud iam workload-identity-pools providers describe "$PROVIDER" --location global \
  --workload-identity-pool "$POOL" >/dev/null 2>&1 ||
  gcloud iam workload-identity-pools providers create-oidc "$PROVIDER" --location global \
    --workload-identity-pool "$POOL" --display-name "GitHub" \
    --issuer-uri "https://token.actions.githubusercontent.com" \
    --attribute-mapping "google.subject=assertion.sub,attribute.repository=assertion.repository,attribute.repository_owner=assertion.repository_owner" \
    --attribute-condition "assertion.repository_owner == '$OWNER'"

for repo in "${REPOS[@]}"; do
  gcloud iam service-accounts add-iam-policy-binding "$DEPLOYER_SA" \
    --role roles/iam.workloadIdentityUser \
    --member "principalSet://iam.googleapis.com/projects/$NUMBER/locations/global/workloadIdentityPools/$POOL/attribute.repository/$OWNER/$repo" >/dev/null
  echo "    $OWNER/$repo puede desplegar"
done

WIF="projects/$NUMBER/locations/global/workloadIdentityPools/$POOL/providers/$PROVIDER"

echo "==> Cargando las variables en GitHub"
declare -A VARS=(
  [GCP_PROJECT_ID]="$PROJECT_ID"
  [GCP_REGION]="$REGION"
  [GCP_WIF_PROVIDER]="$WIF"
  [GCP_DEPLOYER_SA]="$DEPLOYER_SA"
  [GCP_RUNTIME_SA]="$RUNTIME_SA"
  [GCP_AR_REPO]="$AR_REPO"
)
if gh auth status >/dev/null 2>&1; then
  for repo in "${REPOS[@]}"; do
    for k in "${!VARS[@]}"; do
      gh variable set "$k" -R "$OWNER/$repo" -b "${VARS[$k]}"
    done
    echo "    $OWNER/$repo listo"
  done
  echo
  echo "Listo. Para desplegar ahora: gh workflow run deploy -R $OWNER/${REPOS[0]}"
  echo "(desde ahora también se despliega solo en cada push a main)"
else
  echo "gh no tiene sesión iniciada: corré 'gh auth login' y volvé a ejecutar este script,"
  echo "o cargá estas variables a mano en GitHub → Settings → Secrets and variables → Actions → Variables:"
  for k in "${!VARS[@]}"; do echo "    $k = ${VARS[$k]}"; done
fi
