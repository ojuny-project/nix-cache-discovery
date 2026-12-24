package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/den/nix-cache-discovery/internal/availability"
	"github.com/den/nix-cache-discovery/internal/discovery"
	"github.com/den/nix-cache-discovery/internal/status"
)

const DefaultAddress = "http://127.0.0.1:5000"

func Run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: ncd <status|peers|details|pause|unpause> [-addr URL]")
	}

	switch args[0] {
	case "status":
		return runStatus(args[1:], out)
	case "peers":
		return runPeers(args[1:], out)
	case "details":
		return runDetails(args[1:], out)
	case "pause":
		return runPause(args[1:], out)
	case "unpause":
		return runUnpause(args[1:], out)
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func defaultAddress() string {
	if address := strings.TrimSpace(os.Getenv("NCD_ADDR")); address != "" {
		return address
	}

	return DefaultAddress
}

func parseArgs(name string, args []string) (string, []string, error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	address := flags.String("addr", defaultAddress(), "daemon address")

	if err := flags.Parse(args); err != nil {
		return "", nil, err
	}

	return *address, flags.Args(), nil
}

func fetchReport(address string) (status.Report, error) {
	var report status.Report

	response, err := http.Get(strings.TrimRight(address, "/") + status.Path)

	if err != nil {
		return report, fmt.Errorf("cannot reach the daemon at %s: %w", strings.TrimRight(address, "/"), err)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return report, fmt.Errorf("daemon returned %s", response.Status)
	}

	if err := json.NewDecoder(response.Body).Decode(&report); err != nil {
		return report, fmt.Errorf("cannot read daemon status: %w", err)
	}

	return report, nil
}

func age(when time.Time) string {
	if when.IsZero() {
		return "never"
	}

	elapsed := time.Since(when)

	if elapsed < time.Second {
		return "now"
	}

	return elapsed.Round(time.Second).String() + " ago"
}

func resolve(report status.Report, target string) (*status.Peer, error) {
	target = strings.TrimSpace(target)

	if target == "" || strings.EqualFold(target, report.Self.Hostname) {
		return nil, nil
	}

	for _, peer := range report.Peers {
		if strings.EqualFold(target, peer.Hostname) || target == peer.Address {
			match := peer
			return &match, nil
		}
	}

	return nil, fmt.Errorf("no peer matches %q, run ncd peers to list them", target)
}

func runStatus(args []string, out io.Writer) error {
	address, _, err := parseArgs("status", args)

	if err != nil {
		return err
	}

	started := time.Now()
	report, err := fetchReport(address)

	if err != nil {
		return err
	}

	writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(writer, "daemon\t%s\n", strings.TrimRight(address, "/"))
	fmt.Fprintf(writer, "id\t%s\n", report.Self.ID)
	fmt.Fprintf(writer, "hostname\t%s\n", report.Self.Hostname)
	fmt.Fprintf(writer, "port\t%d\n", report.Self.Port)
	fmt.Fprintf(writer, "store\t%s\n", report.Self.StoreDir)
	fmt.Fprintf(writer, "priority\t%d\n", report.Self.Priority)
	fmt.Fprintf(writer, "trusted\t%s\n", yesNo(report.Self.Trusted))
	fmt.Fprintf(writer, "availability\t%s\n", availabilityText(report.Self.Availability))
	fmt.Fprintf(writer, "peers\t%d\n", len(report.Peers))
	fmt.Fprintf(writer, "latency\t%s\n", time.Since(started).Round(time.Millisecond))

	return writer.Flush()
}

func runPeers(args []string, out io.Writer) error {
	address, _, err := parseArgs("peers", args)

	if err != nil {
		return err
	}

	report, err := fetchReport(address)

	if err != nil {
		return err
	}

	if len(report.Peers) == 0 {
		fmt.Fprintln(out, "no peers discovered")
		return nil
	}

	writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "HOSTNAME\tADDRESS\tURL\tAVAILABILITY\tLAST SEEN\tMISSES\tSCORE\tLATENCY")

	for _, peer := range report.Peers {
		hostname := peer.Hostname

		if hostname == "" {
			hostname = "-"
		}

		fmt.Fprintf(
			writer,
			"%s\t%s\t%s\t%s\t%s\t%d\t%.2f\t%s\n",
			hostname,
			peer.Address,
			peer.URL,
			availabilityText(peer.Availability),
			age(peer.LastSeen),
			peer.Misses,
			peer.Score,
			time.Duration(peer.LatencyMS)*time.Millisecond,
		)
	}

	return writer.Flush()
}

func runDetails(args []string, out io.Writer) error {
	address, positional, err := parseArgs("details", args)

	if err != nil {
		return err
	}

	if len(positional) > 1 {
		return errors.New("usage: ncd details [peer]")
	}

	target := ""

	if len(positional) == 1 {
		target = positional[0]
	}

	started := time.Now()
	report, err := fetchReport(address)

	if err != nil {
		return err
	}

	peer, err := resolve(report, target)

	if err != nil {
		return err
	}

	writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	if peer == nil {
		fmt.Fprintf(writer, "peer\tself\n")
		fmt.Fprintf(writer, "url\t%s\n", strings.TrimRight(address, "/"))
		fmt.Fprintf(writer, "id\t%s\n", report.Self.ID)
		fmt.Fprintf(writer, "hostname\t%s\n", report.Self.Hostname)
		fmt.Fprintf(writer, "port\t%d\n", report.Self.Port)
		fmt.Fprintf(writer, "store\t%s\n", report.Self.StoreDir)
		fmt.Fprintf(writer, "priority\t%d\n", report.Self.Priority)
		fmt.Fprintf(writer, "trusted\t%s\n", yesNo(report.Self.Trusted))
		fmt.Fprintf(writer, "availability\t%s\n", availabilityText(report.Self.Availability))
		fmt.Fprintf(writer, "latency\t%s\n", time.Since(started).Round(time.Millisecond))

		return writer.Flush()
	}

	fmt.Fprintf(writer, "peer\t%s\n", peer.Hostname)
	fmt.Fprintf(writer, "url\t%s\n", peer.URL)
	fmt.Fprintf(writer, "address\t%s\n", peer.Address)
	fmt.Fprintf(writer, "id\t%s\n", peer.ID)
	fmt.Fprintf(writer, "availability\t%s\n", availabilityText(peer.Availability))
	fmt.Fprintf(writer, "last seen\t%s\n", age(peer.LastSeen))
	fmt.Fprintf(writer, "misses\t%d\n", peer.Misses)
	fmt.Fprintf(writer, "score\t%.2f\n", peer.Score)
	fmt.Fprintf(writer, "latency\t%s\n", time.Duration(peer.LatencyMS)*time.Millisecond)
	fmt.Fprintf(writer, "failures\t%d\n", peer.Failures)

	if remaining := time.Until(peer.CooldownUntil); remaining > 0 {
		fmt.Fprintf(writer, "cooldown\t%s\n", remaining.Round(time.Second))
	}

	probe, probeErr := fetchEndpoint(peer.URL)

	if probeErr != nil {
		fmt.Fprintf(writer, "endpoint\t%s\n", probeErr)
		return writer.Flush()
	}

	fmt.Fprintf(writer, "hostname\t%s\n", probe.hostname)
	fmt.Fprintf(writer, "port\t%s\n", probe.port)
	fmt.Fprintf(writer, "version\t%s\n", probe.version)
	fmt.Fprintf(writer, "store\t%s\n", probe.storeDir)
	fmt.Fprintf(writer, "priority\t%s\n", probe.priority)
	fmt.Fprintf(writer, "latency\t%s\n", probe.latency.Round(time.Millisecond))

	return writer.Flush()
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}

	return "no"
}

func availabilityText(value string) string {
	return string(availability.Parse(value))
}

func runPause(args []string, out io.Writer) error {
	address, positional, err := parseArgs("pause", args)

	if err != nil {
		return err
	}

	if len(positional) > 1 {
		return errors.New("usage: ncd pause [minutes]")
	}

	minutes := 0

	if len(positional) == 1 {
		minutes, err = strconv.Atoi(positional[0])

		if err != nil || minutes < 0 {
			return errors.New("usage: ncd pause [minutes]")
		}
	}

	return runAvailability(address, "pause", minutes, out)
}

func runUnpause(args []string, out io.Writer) error {
	address, positional, err := parseArgs("unpause", args)

	if err != nil {
		return err
	}

	if len(positional) != 0 {
		return errors.New("usage: ncd unpause")
	}

	return runAvailability(address, "unpause", 0, out)
}

func runAvailability(address, action string, minutes int, out io.Writer) error {
	value, err := sendAvailability(address, action, minutes)

	if err != nil {
		return err
	}

	fmt.Fprintf(out, "availability\t%s\n", value)

	return nil
}

func sendAvailability(address, action string, minutes int) (string, error) {
	body, err := json.Marshal(struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
	}{Action: action, Minutes: minutes})

	if err != nil {
		return "", err
	}

	target := strings.TrimRight(address, "/") + availability.ControlPath
	response, err := http.Post(target, "application/json", bytes.NewReader(body))

	if err != nil {
		return "", fmt.Errorf("cannot reach the daemon at %s: %w", strings.TrimRight(address, "/"), err)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("daemon returned %s", response.Status)
	}

	var result struct {
		Availability string `json:"availability"`
	}

	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("cannot read daemon response: %w", err)
	}

	return availabilityText(result.Availability), nil
}

type endpoint struct {
	hostname string
	port     string
	version  string
	storeDir string
	priority string
	latency  time.Duration
}

func fetchEndpoint(base string) (endpoint, error) {
	started := time.Now()
	probe := endpoint{}
	client := &http.Client{Timeout: 5 * time.Second}

	info, err := fetchValueMap(client, strings.TrimRight(base, "/")+discovery.InfoPath, "=")

	if err != nil {
		return probe, fmt.Errorf("info unreachable: %w", err)
	}

	cacheInfo, err := fetchValueMap(client, strings.TrimRight(base, "/")+status.CacheInfoPath, ":")

	if err != nil {
		return probe, fmt.Errorf("cache info unreachable: %w", err)
	}

	probe.latency = time.Since(started)
	probe.hostname = info["hostname"]
	probe.port = info["port"]
	probe.version = info["version"]
	probe.storeDir = cacheInfo["StoreDir"]
	probe.priority = cacheInfo["Priority"]

	return probe, nil
}

func fetchValueMap(client *http.Client, url, separator string) (map[string]string, error) {
	response, err := client.Get(url)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))

	if err != nil {
		return nil, err
	}

	values := make(map[string]string)

	for _, line := range strings.Split(string(body), "\n") {
		key, value, ok := strings.Cut(line, separator)

		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}

	return values, nil
}
