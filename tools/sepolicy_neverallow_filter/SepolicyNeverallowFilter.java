/*
 * Copyright 2026 The Android Open Source Project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package android.security.cts;

import org.apache.commons.cli.CommandLine;
import org.apache.commons.cli.CommandLineParser;
import org.apache.commons.cli.GnuParser;
import org.apache.commons.cli.HelpFormatter;
import org.apache.commons.cli.Option;
import org.apache.commons.cli.OptionBuilder;
import org.apache.commons.cli.Options;
import org.apache.commons.cli.ParseException;

import java.io.File;
import java.io.PrintWriter;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.List;

/**
 * Host-side Java binary to filter neverallow rules from general_sepolicy.conf
 * based on target build properties.
 */
public final class SepolicyNeverallowFilter {

    public static void main(String[] args) {
        Options options = new Options();

        options.addOption(OptionBuilder
                .withLongOpt("shipping-api-level")
                .hasArgs(1)
                .withDescription("Target shipping API level (required)")
                .isRequired()
                .create("s"));

        options.addOption(OptionBuilder
                .withLongOpt("restricts-ashmem-usage")
                .hasArgs(0)
                .withDescription("Whether the target restricts ashmem usage")
                .create("a"));

        options.addOption(OptionBuilder
                .withLongOpt("debuggable")
                .hasArgs(0)
                .withDescription("Whether the build is debuggable")
                .create("d"));

        options.addOption(OptionBuilder
                .withLongOpt("is-virtual-device")
                .hasArgs(0)
                .withDescription("Whether the target is a virtual device")
                .create("v"));

        options.addOption(OptionBuilder
                .withLongOpt("compatible-property")
                .hasArgs(1)
                .withDescription("Whether compatible property is enforced (default: true)")
                .create("c"));

        CommandLineParser commandParser = new GnuParser();
        CommandLine cmd;

        try {
            cmd = commandParser.parse(options, args);
        } catch (ParseException e) {
            System.err.println(e.getMessage());
            help(options);
            System.exit(1);
            return;
        }

        String[] extraArgs = cmd.getArgs();
        if (extraArgs.length < 2) {
            System.err.println("Error: Missing input or output file path");
            help(options);
            System.exit(1);
            return;
        }

        String inputConf = extraArgs[0];
        String outputConf = extraArgs[1];

        int shippingApiLevel = Integer.parseInt(cmd.getOptionValue('s'));
        boolean restrictsAshmemUsage = cmd.hasOption('a');
        boolean debuggable = cmd.hasOption('d');
        boolean isVirtualDevice = cmd.hasOption('v');
        boolean compatibleProperty = true;

        if (cmd.hasOption('c')) {
            compatibleProperty = Boolean.parseBoolean(cmd.getOptionValue('c'));
        }

        int vsrApiLevel = restrictsAshmemUsage ? 202604 : 202504;

        try {
            String policy = Files.readString(Paths.get(inputConf));
            List<SELinuxNeverallowRule> parsedRules = SELinuxNeverallowRule.parsePolicy(policy, 0);

            try (PrintWriter writer = new PrintWriter(new File(outputConf))) {
                for (SELinuxNeverallowRule rule : parsedRules) {
                    if (rule.isCompatible(
                            shippingApiLevel,
                            vsrApiLevel,
                            compatibleProperty,
                            isVirtualDevice,
                            debuggable)) {
                        writer.println(rule.mText());
                    }
                }
            }
        } catch (Exception e) {
            System.err.println("Failed to filter neverallow rules: " + e.getMessage());
            e.printStackTrace();
            System.exit(1);
        }
    }

    private static void help(Options options) {
        HelpFormatter formatter = new HelpFormatter();
        formatter.printHelp(
                "SepolicyNeverallowFilter <input_conf> <output_conf> [options]",
                options);
    }
}
