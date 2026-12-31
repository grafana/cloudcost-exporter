# Deploying on GCP

The GCP provider uses Application Default Credentials. On GKE, use [Workload Identity](https://cloud.google.com/kubernetes-engine/docs/concepts/workload-identity) so the pod runs as a Google service account without a key file.

## Workload Identity

1. Create a Google service account for cloudcost-exporter and grant it the permissions the enabled collectors need, for example read access to the billing export and Compute Engine APIs.
2. Allow the Kubernetes service account to impersonate it:

   ```sh
   gcloud iam service-accounts add-iam-policy-binding \
     cloudcost-exporter@PROJECT_ID.iam.gserviceaccount.com \
     --role roles/iam.workloadIdentityUser \
     --member "serviceAccount:PROJECT_ID.svc.id.goog[NAMESPACE/cloudcost-exporter]"
   ```

3. Annotate the chart's service account and enable the provider in your values:

   ```yaml
   serviceAccount:
     annotations:
       iam.gke.io/gcp-service-account: cloudcost-exporter@PROJECT_ID.iam.gserviceaccount.com

   containerArgs:
     - -cloud.provider=gcp
     - -gcp.project-id=PROJECT_ID
   ```

   Replace `PROJECT_ID` and `NAMESPACE` with your project and the namespace the chart is installed into. See [`charts/cloudcost-exporter/values.gcp.yaml`](../../../charts/cloudcost-exporter/values.gcp.yaml) for a starting point.

## Outside GKE

Set `GOOGLE_APPLICATION_CREDENTIALS` to a service account key file, or run `gcloud auth application-default login` for local testing. Prefer Workload Identity or an attached service account in production instead of key files.
