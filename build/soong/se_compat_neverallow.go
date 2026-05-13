// Copyright 2026 The Android Open Source Project
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package selinux

import (
	"os"
	"strconv"
	"strings"

	"github.com/google/blueprint/proptools"

	"android/soong/android"
)

func init() {
	android.RegisterModuleType("se_compat_neverallow_test", compatNeverallowTestFactory)
}

type compatNeverallowTestProperties struct {
	// The finalized board API level version, e.g. "202604".
	Board_api_level *string

	// Prebuilt platform files group of target API level, e.g. ":202604_sepolicy_cts_data".
	Cts_data *string `android:"path"`

	// ToT's plat_pub_versioned.cil compiled for {ver}.
	Plat_pub_versioned *string `android:"path"`

	// ToT's vendor_sepolicy.cil compiled for {ver}.
	Vendor_sepolicy *string `android:"path"`

	// ToT's odm_sepolicy.cil compiled for {ver} (optional).
	Odm_sepolicy *string `android:"path"`
}

type compatNeverallowTestModule struct {
	android.ModuleBase
	properties    compatNeverallowTestProperties
	testTimestamp android.OutputPath
}

// se_compat_neverallow_test compares ToT sepolicy with the frozen neverallow assertions
// of a previously finalized board API level.
func compatNeverallowTestFactory() android.Module {
	n := &compatNeverallowTestModule{}
	n.AddProperties(&n.properties)
	android.InitAndroidArchModule(n, android.DeviceSupported, android.MultilibCommon)
	return n
}

func (n *compatNeverallowTestModule) DepsMutator(ctx android.BottomUpMutatorContext) {
	ctx.AddHostToolDependencies("secilc", "sepolicy-analyze", "sepolicy_neverallow_filter", "sbox")
}

func (n *compatNeverallowTestModule) GenerateAndroidBuildActions(ctx android.ModuleContext) {
	n.testTimestamp = pathForModuleOut(ctx, "analyze_out", "timestamp")
	if ctx.Config().SelinuxIgnoreNeverallows() {
		// just touch
		android.WriteFileRule(ctx, n.testTimestamp, "")
		return
	}

	ver := proptools.String(n.properties.Board_api_level)
	if ver == "" {
		ctx.ModuleErrorf("board_api_level must be specified")
		return
	}

	if proptools.String(n.properties.Cts_data) == "" {
		ctx.ModuleErrorf("cts_data must be specified")
		return
	}

	ctsDataPaths := android.PathsForModuleSrc(ctx, []string{*n.properties.Cts_data})
	if len(ctsDataPaths) != 3 {
		ctx.ModuleErrorf("cts_data filegroup must produce exactly 3 files: plat_sepolicy.cil, mapping.cil, general_sepolicy.conf. Found %d", len(ctsDataPaths))
		return
	}

	var prebuiltPlatSepolicy android.Path
	var prebuiltMapping android.Path
	var prebuiltGeneralSepolicy android.Path

	for _, path := range ctsDataPaths {
		baseName := path.Base()
		if strings.HasSuffix(baseName, "_plat_sepolicy.cil") {
			prebuiltPlatSepolicy = path
		} else if strings.HasSuffix(baseName, "_mapping.cil") {
			prebuiltMapping = path
		} else if strings.HasSuffix(baseName, "_general_sepolicy.conf") {
			prebuiltGeneralSepolicy = path
		}
	}

	if prebuiltPlatSepolicy == nil {
		ctx.ModuleErrorf("cts_data filegroup is missing the prebuilt platform CIL file (*_plat_sepolicy.cil)")
		return
	}
	if prebuiltMapping == nil {
		ctx.ModuleErrorf("cts_data filegroup is missing the prebuilt mapping CIL file (*_mapping.cil)")
		return
	}
	if prebuiltGeneralSepolicy == nil {
		ctx.ModuleErrorf("cts_data filegroup is missing the prebuilt general sepolicy conf file (*_general_sepolicy.conf)")
		return
	}

	if proptools.String(n.properties.Plat_pub_versioned) == "" {
		ctx.ModuleErrorf("plat_pub_versioned must be specified")
		return
	}
	if proptools.String(n.properties.Vendor_sepolicy) == "" {
		ctx.ModuleErrorf("vendor_sepolicy must be specified")
		return
	}

	platPubVersioned := android.PathForModuleSrc(ctx, *n.properties.Plat_pub_versioned)
	vendorSepolicy := android.PathForModuleSrc(ctx, *n.properties.Vendor_sepolicy)

	var inputs android.Paths
	inputs = append(inputs, prebuiltPlatSepolicy, prebuiltMapping, platPubVersioned, vendorSepolicy)

	if odm := proptools.String(n.properties.Odm_sepolicy); odm != "" {
		odmSepolicy := android.PathForModuleSrc(ctx, odm)
		inputs = append(inputs, odmSepolicy)
	}

	binaryPolicy := pathForModuleOut(ctx, "secilc_out", "policy")
	rule := android.NewRuleBuilder(pctx, ctx).Sbox(pathForModuleOut(ctx, "secilc_out"), pathForModuleOut(ctx, "secilc_sbox.textproto"))
	rule.Command().BuiltTool("secilc").
		Flag("-m").
		FlagWithArg("-M ", "true").
		Flag("-G").
		Flag("-N").
		FlagWithArg("-c ", strconv.Itoa(PolicyVers)).
		Inputs(inputs).
		FlagWithOutput("-o ", binaryPolicy).
		FlagWithArg("-f ", os.DevNull)

	rule.Build("secilc_vendor_neverallow_compile", "Compile monolithic policy "+ctx.ModuleName())

	filteredNeverallow := pathForModuleOut(ctx, "filter_out", "filtered_neverallow.conf")
	rule = android.NewRuleBuilder(pctx, ctx).Sbox(pathForModuleOut(ctx, "filter_out"), pathForModuleOut(ctx, "filter_sbox.textproto"))

	shippingApiLevel := ctx.DeviceConfig().ShippingApiLevel()
	debuggable := ctx.Config().Debuggable()

	isVirtualDevice := false
	deviceName := ctx.Config().DeviceName()
	if strings.HasPrefix(deviceName, "aosp_cf_") || strings.HasPrefix(deviceName, "cf_") || strings.HasPrefix(deviceName, "vsoc_") || strings.Contains(deviceName, "cuttlefish") {
		isVirtualDevice = true
	}

	shippingApiLevelStr := ""
	if !shippingApiLevel.IsNone() {
		shippingApiLevelStr = strconv.Itoa(shippingApiLevel.FinalOrFutureInt())
	} else {
		shippingApiLevelStr = strconv.Itoa(ctx.Config().PlatformSdkVersion().FinalOrFutureInt())
	}

	cmd := rule.Command().BuiltTool("sepolicy_neverallow_filter").
		Input(prebuiltGeneralSepolicy).
		Output(filteredNeverallow).
		FlagWithArg("--shipping-api-level ", shippingApiLevelStr)

	if debuggable {
		cmd.Flag("--debuggable")
	}
	if isVirtualDevice {
		cmd.Flag("--is-virtual-device")
	}
	if ctx.DeviceConfig().RestrictsAshmemUsage() {
		cmd.Flag("--restricts-ashmem-usage")
	}

	rule.Build("filter_vendor_neverallows", "Filter vendor neverallows for "+ctx.ModuleName())

	rule = android.NewRuleBuilder(pctx, ctx).Sbox(pathForModuleOut(ctx, "analyze_out"), pathForModuleOut(ctx, "analyze_sbox.textproto"))
	msg := `sepolicy-analyze failed. This is most likely due to the use\n` +
		`of ToT's sepolicy changes that violate backward compatibility\n` +
		`with GSI neverallow rules in ` + prebuiltGeneralSepolicy.String() + `.\n\n` +
		`Please backport the neverallow assertion changes to ` + prebuiltGeneralSepolicy.String() + `.\n` +
		`And then please cherry-pick the change to the test branch for CTS.\n`

	rule.Command().BuiltTool("sepolicy-analyze").
		Input(binaryPolicy).
		Text("neverallow").
		Flag("-w").
		FlagWithInput("-f ", filteredNeverallow).
		Text("|| (").BuiltTool("echo").
		Flag("-e").
		Text(`"` + msg + `"`).
		Text("; exit 1)")

	rule.Command().BuiltTool("touch").Output(n.testTimestamp)
	rule.Build("neverallow_vendor-analyze", "Neverallow check: "+ctx.ModuleName())

	ctx.CheckbuildFile(n.testTimestamp)

	moduleInfoJSON := ctx.ModuleInfoJSON()
	moduleInfoJSON.Class = []string{"FAKE"}
	moduleInfoJSON.SystemSharedLibs = []string{"none"}
}

func (n *compatNeverallowTestModule) UseGenericConfig() bool {
	return false
}

func (n *compatNeverallowTestModule) AndroidMkEntries() []android.AndroidMkEntries {
	return []android.AndroidMkEntries{android.AndroidMkEntries{
		OutputFile: android.OptionalPathForPath(n.testTimestamp),
		Class:      "FAKE",
		Include:    "$(BUILD_PHONY_PACKAGE)",
		ExtraEntries: []android.AndroidMkExtraEntriesFunc{
			func(ctx android.AndroidMkExtraEntriesContext, entries *android.AndroidMkEntries) {
				entries.SetPath("LOCAL_ADDITIONAL_DEPENDENCIES", n.testTimestamp)
			},
		},
	}}
}
