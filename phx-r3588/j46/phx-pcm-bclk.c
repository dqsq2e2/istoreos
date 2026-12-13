// SPDX-License-Identifier: GPL-2.0-only
/* Set the J46 I2S2 frame length and framing for the PHX modem sound card. */
#include <linux/clk.h>
#include <linux/module.h>
#include <linux/of.h>
#include <sound/soc.h>

static struct snd_soc_dai *i2s2_dai;
static struct clk *i2s2_mclk;
static unsigned long previous_mclk;
static bool nau_voice;
module_param(nau_voice, bool, 0400);
MODULE_PARM_DESC(nau_voice, "Apply the FM650 NAU8822 voice framing on the I2S master boot");

static bool agcp_voice;
module_param(agcp_voice, bool, 0400);
MODULE_PARM_DESC(agcp_voice, "Apply the FM650 AGCP IIS0 serial voice format");

static unsigned int mclk_hz;
module_param(mclk_hz, uint, 0400);
MODULE_PARM_DESC(mclk_hz, "Set only the I2S2 input clock rate on the I2S master bench");

static unsigned int ratio = 256;
module_param(ratio, uint, 0400);
MODULE_PARM_DESC(ratio, "I2S2 BCLKs per frame");

static unsigned int framing = SND_SOC_DAIFMT_DSP_A;
module_param(framing, uint, 0400);
MODULE_PARM_DESC(framing, "ASoC data format (1 I2S, 3 left-justified, 4 DSP-A, 5 DSP-B)");

static bool invert_bclk = true;
module_param(invert_bclk, bool, 0400);
MODULE_PARM_DESC(invert_bclk, "Invert the I2S2 bit clock");

static bool external_clock;
module_param(external_clock, bool, 0400);
MODULE_PARM_DESC(external_clock, "Put I2S2 in I2S clock-consumer mode for a modem clock probe");

static bool from_codec;
module_param(from_codec, bool, 0400);
MODULE_PARM_DESC(from_codec, "Switch idle J46 from the stock codec clock to the AGCP host clock");

static bool clock_matches(struct device_node *sound, bool codec)
{
	struct device_node *source, *bitclock, *frame;
	bool provider;

	source = of_get_child_by_name(sound, codec ? "simple-audio-card,codec" :
				      "simple-audio-card,cpu");
	bitclock = of_parse_phandle(sound, "simple-audio-card,bitclock-master", 0);
	frame = of_parse_phandle(sound, "simple-audio-card,frame-master", 0);
	provider = source && bitclock == source && frame == source;
	of_node_put(source);
	of_node_put(bitclock);
	of_node_put(frame);
	return provider;
}

static int change_mclk(void)
{
	int error;

	i2s2_mclk = clk_get(i2s2_dai->dev, "i2s_clk");
	if (IS_ERR(i2s2_mclk))
		return PTR_ERR(i2s2_mclk);

	previous_mclk = clk_get_rate(i2s2_mclk);
	error = clk_set_rate(i2s2_mclk, mclk_hz);
	if (!error && abs((long)clk_get_rate(i2s2_mclk) - mclk_hz) > 1)
		error = -ERANGE;
	if (error) {
		clk_set_rate(i2s2_mclk, previous_mclk);
		clk_put(i2s2_mclk);
	}
	return error;
}

static int __init phx_pcm_bclk_init(void)
{
	struct snd_soc_dai_link_component endpoint = { };
	struct device_node *sound;
	const char *format;
	unsigned int polarity;
	int error;

	if (!of_machine_is_compatible("phx,phx-r3588"))
		return -ENODEV;
	if (from_codec && (!agcp_voice || !invert_bclk || external_clock))
		return -EINVAL;
	if (agcp_voice && (nau_voice || mclk_hz != 12288000 || ratio != 64 ||
			   framing != SND_SOC_DAIFMT_I2S))
		return -EINVAL;
	if (nau_voice && (mclk_hz != 12288000 || ratio != 256 ||
			  framing != SND_SOC_DAIFMT_DSP_A || !invert_bclk))
		return -EINVAL;
	if (ratio != 256 && ratio != 128 && ratio != 64 && ratio != 32)
		return -EINVAL;
	if (framing != SND_SOC_DAIFMT_I2S &&
	    framing != SND_SOC_DAIFMT_LEFT_J &&
	    framing != SND_SOC_DAIFMT_DSP_A &&
	    framing != SND_SOC_DAIFMT_DSP_B)
		return -EINVAL;

	sound = of_find_node_by_path("/sound-modem");
	if (!sound)
		return -ENODEV;
	error = of_property_read_string(sound, "simple-audio-card,format", &format);
	if (!error && mclk_hz)
		error = strcmp(format, "i2s") || !clock_matches(sound, from_codec) ||
			mclk_hz != 12288000 || external_clock ? -EINVAL : 0;
	else if (!error && external_clock)
		error = strcmp(format, "i2s") || !clock_matches(sound, from_codec) ||
			framing != SND_SOC_DAIFMT_I2S || ratio != 64 ? -EINVAL : 0;
	else if (!error && (strcmp(format, "dsp_a") ||
		 of_find_property(sound, "simple-audio-card,bitclock-master", NULL)))
		error = -EINVAL;
	of_node_put(sound);
	if (error)
		return error;

	endpoint.of_node = of_find_node_by_path("/i2s@fe490000");
	if (!endpoint.of_node)
		return -ENODEV;
	i2s2_dai = snd_soc_find_dai_with_mutex(&endpoint);
	of_node_put(endpoint.of_node);
	if (!i2s2_dai)
		return -ENODEV;
	if (mclk_hz) {
		error = change_mclk();
		if (error || (!nau_voice && !agcp_voice))
			return error;
	}

	error = snd_soc_dai_set_bclk_ratio(i2s2_dai, ratio);
	if (error)
		goto restore_clock;

	polarity = invert_bclk ? SND_SOC_DAIFMT_IB_NF : SND_SOC_DAIFMT_NB_NF;
	if (external_clock)
		error = snd_soc_dai_set_fmt(i2s2_dai, framing | polarity |
					    SND_SOC_DAIFMT_BC_FC);
	else
		error = snd_soc_dai_set_fmt(i2s2_dai, framing | polarity |
					    SND_SOC_DAIFMT_BP_FP);
	if (error)
		snd_soc_dai_set_bclk_ratio(i2s2_dai, 64);
restore_clock:
	if (error && (nau_voice || agcp_voice)) {
		clk_set_rate(i2s2_mclk, previous_mclk);
		clk_put(i2s2_mclk);
	}
	return error;
}

static void __exit phx_pcm_bclk_exit(void)
{
	if (mclk_hz) {
		clk_set_rate(i2s2_mclk, previous_mclk);
		clk_put(i2s2_mclk);
		if (!nau_voice && !agcp_voice)
			return;
	}
	snd_soc_dai_set_bclk_ratio(i2s2_dai, 64);
	if (external_clock || nau_voice || agcp_voice) {
		snd_soc_dai_set_fmt(i2s2_dai, SND_SOC_DAIFMT_I2S |
				    SND_SOC_DAIFMT_NB_NF | (from_codec ? SND_SOC_DAIFMT_BC_FC :
						   SND_SOC_DAIFMT_BP_FP));
		return;
	}
	snd_soc_dai_set_fmt(i2s2_dai, SND_SOC_DAIFMT_DSP_A |
			    SND_SOC_DAIFMT_IB_NF | SND_SOC_DAIFMT_BP_FP);
}

module_init(phx_pcm_bclk_init);
module_exit(phx_pcm_bclk_exit);
MODULE_DESCRIPTION("PHX-R3588 J46 lab serial audio framing");
MODULE_LICENSE("GPL");
