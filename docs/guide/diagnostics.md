# Diagnostics

Use Network Toolkit to test reachability, routes, name resolution and TCP connectivity.

## Test a host
Open **Test a target** in the Diagnose group and enter the hostname or IP address once. The tabs at the top switch between tests; the target stays the same:
1. **Device check:** name lookup, ping and selected TCP ports in one run.
2. **Ping:** replies, loss and response times. Select *Run until stopped* to keep watching.
3. **Trace route:** the sequence of hops to the target.
4. **DNS:** name lookup and records.
5. **Ports:** whether particular TCP services are reachable.
6. **Monitor:** repeated ICMP or TCP checks with a response-time chart, for a sample count or until stopped.
7. **Details:** hostname, MAC address and model information a single IPv4 device advertises.

In wide windows the Configuration panel sits beside the results: drag the divider to resize it, double-click it to hide it, and use ⇄ at the bottom of the panel (or of its narrow strip when hidden) to move it to the other side. Entry details, device details in Network discovery and packet details in Packet capture have a position menu (Auto, Right, Left or Bottom).

Each tab shows a dot for its latest run against the current target: green finished, yellow running, red failed, faint not yet run. Switching tabs never starts a test. Test a target reopens the test you used last, and command search (Ctrl+Shift+P) still finds every test by its full name (for example Connection monitor or Device details).

Drag a tab to put the tests in the order you prefer, or focus a tab and press Alt+Shift+Left or Right. Test a target and Test a website each keep their own order, and it is kept when you restart the app. By default Test a target lists Monitor, Ping, Trace route, DNS, Ports, Device check and Details.

Ping, Ports, Monitor and Trace route check one target. To check every device on a network or address range, select **Scan a network in Network discovery**; saved ranges also open there.

## Test a website
Open **Test a website** and enter the address once:
- **HTTP check:** status, timing, redirects and headers. A bare hostname such as `example.com` is checked as `https://example.com`.
- **TLS certificate:** the server certificate, validity and trust result. A full address such as `https://example.com/login` is checked using its hostname.

## Packet capture
Packet capture records this computer's network traffic while a problem happens, then explains what it found in everyday words. You don't need to know how to read packets.
1. Open **Packet capture**. In **Set up a new capture**, say what the problem is, choose the network connection (Wi-Fi or Ethernet) and, if you know it, enter the website or device that fails. Select **Start**.
2. While it records, try the failing website, app or device once. The recording panel shows the time, the packet count and what to do.
3. Select **Stop and analyse**.

On Windows versions without Windows Packet Monitor (Windows Server 2016, and Windows 10 before version 2004) capture records with Windows network tracing (`netsh trace`), which is built into Windows, so nothing has to be installed. Packets appear after you stop, and stopping can take up to a minute.

The result starts with a verdict, such as *2 problems found* or *No problems found in this capture*. Each problem has a plain headline (for example *The name files.example.com does not exist*), what it usually means and what to check next. **Technical details** and **View example packets** keep the exact evidence.

**Check a website or device** follows one name or address through the recording, step by step: finding its address, reaching it, connecting and its reply. It shows the step where it stopped. It reads the recording only; nothing is sent.

**Packets** lists every packet under a traffic graph. Each bar of the graph is the number of packets recorded in a short stretch of time (the caption says how long, such as 1 s), measured from zero; a mark above a bar means some of its packets carry a clue. Hover a bar for its times, packets, bytes and rates, or click it to list its packets. Hovering a packet in the list marks its bar. The strip beside the list is a map of the capture, one line per packet in the same color as its row, like the Text Editor's Document Map. A bright outline marks the packets on screen and moves down the map as you move through the list. Scroll the mouse wheel over the map to look around without moving the list (scrolling the list brings the map back); drag the outline to move the list, holding it near the map's top or bottom edge to keep going; click a line to go to that packet. A whole-capture map can be added in **Colors & maps**. **Map colors** above the list says what each color means. Change the colors in **Colors & maps**.

**Conversations** shows whether each connection worked, was refused or got no reply, with service names (such as Remote Desktop or Secure web) and device names learned from name lookups in the recording. **Save as** stores the packets as PCAPNG or PCAP for other packet tools, or as a CSV, JSON or text summary. You can also open a saved PCAP or PCAPNG file.

A recording sees this computer's traffic, not every device on the network, and encrypted contents stay encrypted. A short recording with no findings does not prove the network is healthy.

## Speed test
**Speed test** measures download, upload, latency (round-trip time) and jitter (how much the latency changes from one reply to the next). It has two tabs.

**Internet** measures this computer's connection to the Internet through Cloudflare's public speed test service (speed.cloudflare.com). Select **Start Internet test**. The result also shows the Cloudflare location that answered and the public address it saw.

**LAN** measures the network between two computers that both run Network Toolkit, so you can test a link, a switch or a Wi-Fi access point without the Internet in the way. Nothing else is installed on either computer.
1. On the first computer, open **Speed test** → **LAN** and select **Start server** under *Let other computers test to this one*. It shows this computer's addresses and a six digit access code. Windows may ask whether Network Toolkit may accept connections on your network; allow it for the networks you want to test.
2. On the second computer, open **Speed test** → **LAN**, enter one of those addresses, the port (5299 unless you changed it) and the access code, then select **Start LAN test**.
3. Select **Stop server** on the first computer when you are done. A wrong access code is refused, and after ten wrong codes in a minute that computer has to wait.

Download is data sent from the other end to this computer; upload is the reverse. Both directions use several connections at once (**Connections**, 4 by default) for **Seconds each way** (10 by default, 3 to 30). The first moments of each direction are left out of the result, because a new connection starts slowly. **Latency while downloading** and **while uploading** show how much the latency grows when the link is busy: a large increase points to an overloaded router or link (bufferbloat).

The test moves real data, about 250 MB at 100 Mbps with the default settings and more on faster connections, so avoid it on metered connections. Results depend on Wi-Fi, other traffic, VPNs and the far end; on a fast LAN a computer's own disk, CPU or network adapter can be the limit. **Copy result** copies a short summary. The history lists the tests of this session only and is not saved.

## Other diagnostics
Network discovery, SMTP test, Packet capture and Speed test have their own entries. Adapters, routes, ARP, connections, Wi-Fi and the Hosts file are tabs in **Local network**. Network tests operate only on networks and equipment you are authorized to inspect.

## Safety
Review the chosen target, scope and options before starting any scans. A timeout or an unanswered probe does not by itself prove the device is down. See [Network configuration](network-config.md) for protected system changes.
