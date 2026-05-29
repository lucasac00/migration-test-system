# Nova Server Migration Code Mapping

This document provides a highly-detailed mapping of the Nova code execution path when an administrator or user calls the `openstack server migrate` command. It is split into **Cold Migration** (often synonymous with 'resize') and **Live Migration**.

---

## Part 1: Cold Migration (Resize)

Cold migration transfers an instance while it is powered off. Nova functionally treats a purely node-to-node cold migration as a "resize" operation where the flavor remains strictly identical.

### 1. User Input & API Request

**CLI Command:**
```bash
openstack server migrate <server_id>
```

**Underlying HTTP Request:**
```json
POST /servers/<server_id>/action
{
    "migrate": null
}
```

### 2. API Entry Point (`nova/api/openstack/compute/migrate_server.py`)

The request hits the `migrate` action controller. In the `_migrate` method, it directly delegates the execution to the `resize` function of the Compute API.

```python
    @wsgi.action('migrate')
    def _migrate(self, req, id, body):
        """Permit admins to migrate a server to a new host."""
        ...
        try:
            self.compute_api.resize(req.environ['nova.context'], instance,
                                    host_name=host_name)
        except exception.OverQuota as e:
            ...
```

### 3. Compute API & Scheduler (`nova/compute/api.py` & Conductor)

- **`compute_api.resize()`**: Confirms the instance is in an active/stopped state, commits state transitions (`MIGRATING`), and packages the arguments.
- It delegates to the **Conductor** task (`MigrationTask`).
- The conductor utilizes the Scheduler (specifically through `query_client.select_destinations()`) to find target nodes.
- Once a target node is elected, Conductor casts RPC signals back to the active `nova-compute` node holding the source instance.

### 4. Source Compute Manager (`nova/compute/manager.py`)

The source node invokes `resize_instance()`. It informs the hypervisor to turn the VM off and manually move the persistent and temporary disks to the new host.

```python
        # nova/compute/manager.py
        def resize_instance(self, context, instance, image_meta,
                            migrations, ...):
            ...
            location = self.driver.migrate_disk_and_power_off(
                    context, instance, dest, flavor, network_info,
                    block_device_info, timeout, retry_interval)
```

### 5. Virt Driver Downward Execution & Scanning (`nova/virt/libvirt/driver.py`)

In the Libvirt driver, `migrate_disk_and_power_off` physically inspects the ephemeral disks mapped in the database and assesses block paths. It ensures you cannot migrate down to a flavor smaller than the current instance mapping before transferring files via system-level replication (SSH/Rsync/Scp).

```python
    def migrate_disk_and_power_off(self, context, instance, dest,
                                   flavor, network_info,
                                   block_device_info=None, ...):
        ...
        ephemerals = driver.block_device_info_get_ephemerals(block_device_info)
        eph_size = (block_device.get_bdm_ephemeral_disk_size(ephemerals) or
                    instance.flavor.ephemeral_gb)

        root_down = flavor.root_gb < instance.flavor.root_gb
        ephemeral_down = flavor.ephemeral_gb < eph_size
        ...
        # Continues onto disk migration orchestration via rsync/scp
```

---

## Part 2: Live Migration

Live migration seamlessly moves a running VM (its memory space and disk blocks if storage isn't shared) with virtually zero downtime.

### 1. User Input & API Request

**CLI Command:**
```bash
openstack server migrate --live <target_host> <server_id>
```

**Underlying HTTP Request:**
```json
POST /servers/<server_id>/action
{
    "os-migrateLive": {
        "host": "compute-02",
        "block_migration": "auto"
    }
}
```

### 2. API Entry Point (`nova/api/openstack/compute/migrate_server.py`)

This specific `os-migrateLive` action is caught by `_migrate_live()`, which instead calls the dedicated `live_migrate` endpoint on the Compute layer.

```python
    @wsgi.action('os-migrateLive')
    def _migrate_live(self, req, id, body):
        """Permit admins to (live) migrate a server to a new host."""
        ...
        try:
            self.compute_api.live_migrate(context, instance,
                block_migration, disk_over_commit, host, force, async_)
        ...
```

### 3. Compute API & Scheduler (`nova/compute/api.py` & Conductor)

- **`compute_api.live_migrate()`**: Again validates states and host specifics.
- Passes operation down to Conductor via `LiveMigrationTask`. 
- Identifies and verifies the specific destination compute capabilities (networking, shared storage architectures). 

### 4. Source Compute Manager (`nova/compute/manager.py`) 

The compute manager begins an intricate dance between the source node turning over data, and the destination node catching it.

- `pre_live_migration`: Executed on the destination to setup volume bounds and network interfaces (VIFs plugin).
- `live_migration`: Bootstraps the driver execution on the source to begin memory flushing and block stream multiplexing.
- `_post_live_migration`: Cleans up origin storage bindings and bridge interfaces once standard operations are complete.

### 5. Virt Driver Downward Execution & Scanning (`nova/virt/libvirt/driver.py`)

Unlike Cold Migration which strictly uses database entries, Live Migration dynamically scans the QEMU/KVM hypervisor for active mapped disks to migrate block resources natively alongside RAM chunks. 

The `_live_migration_copy_disk_paths()` checks the physical disks mapped recursively to filter out swap spaces, ReadOnly drives, and physical devices from strictly copyable files natively.

```python
    def _live_migration_copy_disk_paths(self, context, instance, guest):
        disk_paths = []
        device_names = []
        block_devices = []

        # Scrape logical BDM mapping natively over Cinder structures
        ...
        for dev in guest.get_all_disks():
            if dev.readonly or dev.shareable:
                continue
            if dev.source_type not in ["file", "block"]:
                continue
            if dev.target_dev in block_devices:
                continue
                
            disk_paths.append(dev.source_path)
            device_names.append(dev.target_dev)
            
        return (disk_paths, device_names)
```
These disks are subsequently provided to Libvirt's internal `migrateToURI3` streaming implementation to replicate over sockets.
