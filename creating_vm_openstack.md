# Creating a VM in OpenStack

Make sure the controller node has these installed:
sudo apt install python3-openstackclient, python3-glanceclient


1. Create a flavor (Virtual Hardware)
```
openstack flavor create --ram 2048 --disk 20 --vcpus 2 web.flavor
```
2. Upload an image to Glance
```
wget https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img
openstack image create "Ubuntu 24.04" \
  --file noble-server-cloudimg-amd64.img \
  --disk-format qcow2 --container-format bare \
  --public
```

3. Create the internal network
```
sudo ip link set ens8 up
sudo ip link set br-ex up
openstack network create \
  --external \
  --provider-physical-network physnet1 \
  --provider-network-type flat \
  ext-net
```

4. Create the External Subnet
```
openstack subnet create --network ext-net \
  --allocation-pool start=172.18.15.50,end=172.18.15.200 \
  --dns-nameserver 8.8.8.8 \
  --gateway 172.18.0.1 \
  --subnet-range 172.18.0.0/20 \
  ext-subnet
```

5. Create an internal tenant network
```
openstack network create int-net
openstack subnet create --network int-net \
  --dns-nameserver 8.8.8.8 --gateway 10.0.0.1 \
  --subnet-range 10.0.0.0/24 int-subnet
```

6. Create a router
```
openstack router create main-router
openstack router set main-router --external-gateway ext-net
openstack router add subnet main-router int-subnet
```

7. Configure security groups (Allow SSH, HTTP, Ping)
```
openstack security group create web-sg
openstack security group rule create --protocol tcp --dst-port 22 web-sg
openstack security group rule create --protocol tcp --dst-port 80 web-sg
openstack security group rule create --protocol icmp web-sg
```

8. Create an SSH keypair
```
ssh-keygen -t rsa -f ~/.ssh/openstack_key
openstack keypair create --public-key ~/.ssh/openstack_key.pub my-key
```

9. Launch the instance
```
openstack server create --flavor web.flavor \
  --image "Ubuntu 24.04" \
  --network int-net \
  --security-group web-sg \
  --key-name my-key web-server
```
10. Assign a floating IP
```
openstack floating ip create ext-net
# Note the IP address returned by the previous command, then assign it:
openstack server add floating ip web-server <YOUR_NEW_FLOATING_IP>
sudo ip route add <YOUR_NEW_FLOATING_IP> dev br-ex
```
11. Access your VM
ssh -i ~/.ssh/openstack_key ubuntu@172.18.15.127
```









E1) How to find subnet range
Step 1: SSH into one of your OpenStack VMs
Connect to your controller or compute node using its public IP.

Step 2: Check the Routing Table
Once inside the VM, look at the kernel routing table to identify the network CIDR and the default gateway assigned by Magalu Cloud's VPC. Run:

```
ip route
```

Look for two specific lines in the output:

The default route (to find the gateway):
```
default via 172.18.0.1 dev ens3 proto dhcp src 172.18.3.224 metric 100 
```
Here, your gateway is 172.18.0.1.

The local subnet route (to find the VPC Subnet CIDR):
```
172.18.0.0/20 dev ens3 proto kernel scope link src 172.18.3.224 metric 100 
```
Here, your overall subnet range is 172.18.0.0/20.

(Note: Even though OpenStack uses ens8 for the external bridge, ens8 is attached to the exact same VPC Layer 2 network as ens3, so the subnet and gateway are identical).

Step 3: Determine your Allocation Pool
You don't want OpenStack handing out Floating IPs that Magalu Cloud might also try to assign to new VMs via DHCP.

Magalu Cloud typically allocates VM IPs starting from the lower end of the subnet (e.g., 172.18.3.x in a /20).
To avoid collisions, pick a block of IPs at the absolute top end of your subnet range.
For a 172.18.0.0/20 subnet, the usable IPs go up to 172.18.15.254. So a safe allocation pool would be 172.18.15.50 to 172.18.15.200.
