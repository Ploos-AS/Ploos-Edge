# Backup and recovery

Customers own their data and choose backup destinations and retention. Set a recovery point objective for acceptable data loss and a recovery time objective for acceptable downtime per deployment.

## Backup

Capture application databases and files at a consistent point using module-supported exports, snapshots or a maintenance window. Include the deployment revision, required images or offline bundle, site configuration and the information needed to recover secrets and certificates. Protect secrets and keys separately with access controls that remain usable after appliance loss.

Keep encrypted copies away from the appliance. Verify archive integrity, log failures locally and exercise restores on isolated hardware on a recurring schedule. Retain enough compatible versions to recover across application migrations.

## Recovery

1. Prepare a compatible host and verify recovery artifacts.
2. Restore local configuration, credentials and trust material. Stage the deployment revision that matches the backup.
3. Restore module data using documented ordering and schema requirements.
4. Verify service health, records, local authentication and access permissions on an isolated network before returning the appliance to service.
5. Record observed data loss and elapsed recovery time, then reconcile them with the deployment objectives.
